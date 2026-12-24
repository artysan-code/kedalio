package online

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Checker looks at the address the way a stranger's computer does: the name asked of public DNS servers (this computer
// may know a private shortcut to itself), the certificate judged by the usual authorities, no key.
type Checker struct {
	// Lookup gives the public IPv4 addresses of a name. Claude uses IPv4 only.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	// Dial opens a connection to an address and port.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Roots replaces the usual certificate authorities, for a test with its own; nil in the program.
	Roots *x509.CertPool
}

// UnsafeError is a check that found the address open in a way it must not be: it has to be closed, not waited for.
type UnsafeError struct{ Why string }

func (e UnsafeError) Error() string { return e.Why }

// carrierNAT is the range Tailscale (and mobile operators) use inside: public DNS never gives it for a public address.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

func public(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && !carrierNAT.Contains(a)
}

// PublicLookup asks public DNS servers, one after the other. A name just made is known to some before others.
func PublicLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	var last error
	for _, server := range []string{"1.1.1.1:53", "8.8.8.8:53", "9.9.9.9:53"} {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, server)
		}}
		// the final dot: no search domain of this network is tried
		ips, err := r.LookupNetIP(ctx, "ip4", host+".")
		if err != nil {
			last = err
			continue
		}
		var out []netip.Addr
		for _, ip := range ips {
			if ip = ip.Unmap(); public(ip) {
				out = append(out, ip)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		last = errors.New("the name leads to a private address")
	}
	return nil, last
}

// forged is a documentation address (RFC 5737) no visitor has.
const forged = "203.0.113.7"

// Check runs every check once and tells each good one to ok. The error is an UnsafeError when the address must be
// closed; any other may pass by itself in a minute (a name or a certificate being made).
func (c Checker) Check(ctx context.Context, s Settings, ok func(string)) error {
	ips, err := c.Lookup(ctx, s.Host())
	if err != nil {
		return fmt.Errorf("the internet does not know the name %s yet (%w)", s.Host(), err)
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		// a redirect is an answer here, not a way to go on
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{RootCAs: c.Roots, MinVersion: tls.VersionTLS12},
			// no proxy of this computer: a stranger has none
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				var last error
				for _, ip := range ips {
					conn, err := c.Dial(ctx, network, net.JoinHostPort(ip.String(), port))
					if err == nil {
						return conn, nil
					}
					last = err
				}
				return nil, last
			},
		},
	}

	seen, found, err := c.ask(ctx, client, s, s.Address, "")
	if err != nil {
		return fmt.Errorf("%s does not answer yet (%w)", s.Address, err)
	}
	if !found {
		return fmt.Errorf("%s answers, but it is not this Kedalio", s.Address)
	}
	ok("the address answers over https, with a valid certificate, and it is this Kedalio")

	// the limits against guessing count per visitor: whoever could write their own address would have no limit, and a
	// way in that hides everybody behind one would let a stranger lock the owner out
	if ip, err := netip.ParseAddr(strings.TrimSuffix(seen, "/64")); err != nil || ip.IsLoopback() {
		return UnsafeError{"the way in does not say who is visiting (it reports " + seen + "), so the limits against guessing would count everybody as one"}
	}
	lied, _, err := c.ask(ctx, client, s, s.Address, forged)
	if err != nil {
		return err
	}
	if lied == forged {
		return UnsafeError{"a visitor can choose the address the limits see, so they would not stop anybody"}
	}
	ok("visitors are told apart, so the limits against guessing work")

	var meta struct{ Issuer string }
	if status, body, err := get(ctx, client, http.MethodGet, s.Address+"/.well-known/oauth-authorization-server"); err != nil {
		return err
	} else if status != http.StatusOK || json.Unmarshal(body, &meta) != nil || meta.Issuer != s.Address {
		return fmt.Errorf("the sign-in at %s is not ready (status %d, issuer %q)", s.Address, status, meta.Issuer)
	}
	if status, _, err := get(ctx, client, http.MethodPost, s.Address+"/mcp"); err != nil {
		return err
	} else if status != http.StatusUnauthorized {
		return UnsafeError{fmt.Sprintf("the memory answered a stranger with status %d instead of asking for a sign-in", status)}
	}
	ok("without your sign-in the memory answers nobody")

	// no answer at all is the best answer; a redirect to https is fine
	if _, found, err := c.ask(ctx, client, s, "http://"+s.Host(), ""); err == nil && found {
		return UnsafeError{"the memory also answers without https: the proxy in front must redirect or refuse plain http"}
	}
	ok("nothing answers in the clear, without https")
	return nil
}

// ask sends the question only this computer can ask, and is whether the answer came from the same key. visitor is who
// the server thinks asked; claim, when set, is what the request says of itself in every header a proxy may write.
func (c Checker) ask(ctx context.Context, client *http.Client, s Settings, origin, claim string) (visitor string, found bool, err error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", false, err
	}
	nonce := hex.EncodeToString(b[:])
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+CheckPath, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set(checkHeader, nonce+"."+sign(s.Key, "ask", nonce))
	if claim != "" {
		for _, h := range slices.Compact([]string{s.IPHeader, "X-Forwarded-For"}) {
			if h != "" {
				req.Header.Set(h, claim)
			}
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()
	var a checkAnswer
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&a); err != nil {
		if res.StatusCode >= 500 {
			return "", false, fmt.Errorf("status %d", res.StatusCode)
		}
		return "", false, nil
	}
	return a.Visitor, hmac.Equal([]byte(a.Proof), []byte(sign(s.Key, "answer", nonce))), nil
}

func get(ctx context.Context, client *http.Client, method, u string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return 0, nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return res.StatusCode, b, err
}

// Gone is whether the address stopped answering for this Kedalio.
func (c Checker) Gone(ctx context.Context, s Settings) bool {
	err := c.Check(ctx, s, func(string) {})
	var unsafe UnsafeError
	return err != nil && !errors.As(err, &unsafe)
}
