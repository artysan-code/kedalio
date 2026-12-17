package ai

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// MaxBody is the most of a provider's answer that is read.
const MaxBody = 4 << 20

// Policy says where a call may go: the scheme of the configured base, and whether the owner ticked "local network".
type Policy struct {
	Scheme string
	// LocalNet lets an https address resolve to a private, link-local or loopback address. Only the "compatible" entry
	// has it, by the owner's tick.
	LocalNet bool
}

var errAddress = errors.New("the provider's address resolves to a place this setting does not allow")

// cgnat is 100.64.0.0/10, shared address space that IsPrivate does not cover.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// notGlobalV4 are the IPv4 ranges IsGlobalUnicast accepts that are still not the public internet: shared space, the
// benchmarking range, the IETF protocol assignments and the reserved class E.
var notGlobalV4 = []netip.Prefix{
	cgnat,
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96")
	sixTo4 = netip.MustParsePrefix("2002::/16")
)

// embedded is the IPv4 address an IPv6 one carries (NAT64, 6to4), which is where a call to it really lands.
func embedded(ip netip.Addr) (netip.Addr, bool) {
	b := ip.As16()
	switch {
	case nat64.Contains(ip):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case sixTo4.Contains(ip):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// global is whether ip is an address of the public internet.
func global(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Is6() {
		if v4, ok := embedded(ip); ok {
			return global(v4)
		}
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is4() {
		for _, pf := range notGlobalV4 {
			if pf.Contains(ip) {
				return false
			}
		}
	}
	return true
}

// allowed is whether a call may connect to ip. It is checked after the name was resolved, in the dialer, so a name that
// points somewhere else (or changes between two lookups) is judged by where it lands.
func (p Policy) allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if p.Scheme == "http" {
		return ip.IsLoopback() // a key never travels in the clear beyond this computer
	}
	if !global(ip) {
		return p.LocalNet
	}
	return true
}

func (p Policy) control(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !p.allowed(ap.Addr()) {
		return errAddress
	}
	return nil
}

// NewHTTPClient is the client of every call to a provider: no proxy (the environment's would see the key and the
// prompt), no redirect, the address checked at the dialer, and only the one host of base.
func NewHTTPClient(base *url.URL, pol Policy) *http.Client {
	pol.Scheme = base.Scheme
	d := &net.Dialer{Timeout: 15 * time.Second, Control: pol.control}
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            d.DialContext,
		TLSHandshakeTimeout:    15 * time.Second,
		ResponseHeaderTimeout:  60 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DisableCompression:     true, // a stream is read as it comes
		MaxIdleConns:           2,
		IdleConnTimeout:        30 * time.Second,
	}
	return &http.Client{
		Transport:     oneHost{host: base.Host, scheme: base.Scheme, rt: tr},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// oneHost refuses any request that is not to the configured host, and caps what is read of an answer.
type oneHost struct {
	host, scheme string
	rt           http.RoundTripper
}

func (o oneHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.host || r.URL.Scheme != o.scheme {
		return nil, fmt.Errorf("refused: not %s://%s", o.scheme, o.host)
	}
	resp, err := o.rt.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = &capped{rc: resp.Body, left: MaxBody}
	return resp, nil
}

var errTooBig = errors.New("the provider's answer is larger than the limit")

type capped struct {
	rc   io.ReadCloser
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left <= 0 {
		// exactly the limit is an answer that fits; only a byte beyond it is too much
		var one [1]byte
		n, err := c.rc.Read(one[:])
		if n > 0 {
			return 0, errTooBig
		}
		return 0, err
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.rc.Read(p)
	c.left -= int64(n)
	return n, err
}

func (c *capped) Close() error { return c.rc.Close() }

// Loopback is whether a base URL names this computer: "localhost" or a loopback address. The name only decides whether
// a key may be empty; where a call goes is decided at the dialer.
func Loopback(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Unmap().IsLoopback()
}
