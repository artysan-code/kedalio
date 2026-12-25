// Package online is what `kedalio-core online` is made of: the way in from the internet (Tailscale Funnel, or an https
// address the owner already has), the server behind it, the check from outside, the service that keeps it running and
// the carrying of a memory to another machine. docs/online.md is the owner's page.
package online

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Exec runs a program and gives what it wrote to stdout. With live set, both its outputs are also copied there as they
// come: a program that waits for the owner (a page to open) has to be read while it waits. A variable shape so that a
// test needs no program.
type Exec func(ctx context.Context, live io.Writer, name string, args ...string) (string, error)

// RunProgram is the Exec of the real thing. The error carries what the program said on stderr.
func RunProgram(ctx context.Context, live io.Writer, name string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	c.Stdout, c.Stderr = &out, &errb
	if live != nil {
		c.Stdout, c.Stderr = io.MultiWriter(&out, live), io.MultiWriter(&errb, live)
	}
	err := c.Run()
	if err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
	}
	return out.String(), err
}

// FindTailscale is the path of the tailscale program, "" when there is none. The macOS and Windows applications do not
// put it on the PATH.
func FindTailscale(goos string, look func(string) (string, error), exists func(string) bool) string {
	if p, err := look("tailscale"); err == nil {
		return p
	}
	for _, p := range map[string][]string{
		"darwin":  {"/Applications/Tailscale.app/Contents/MacOS/Tailscale"},
		"windows": {`C:\Program Files\Tailscale\tailscale.exe`},
	}[goos] {
		if exists(p) {
			return p
		}
	}
	return ""
}

// Tailscale drives the tailscale program on this computer.
type Tailscale struct {
	Bin string
	Run Exec
}

// Node is this computer as Tailscale knows it.
type Node struct {
	// State is Tailscale's own word: Running, NeedsLogin, Stopped, NoState…
	State string
	// Host is the public name of this computer, without the final dot ("" while it has none).
	Host string
	// KeyExpiry is when Tailscale wants the owner to sign in again, after which the address stops answering; zero: never.
	KeyExpiry time.Time
}

// Node asks Tailscale who this computer is.
func (t Tailscale) Node(ctx context.Context) (Node, error) {
	out, err := t.Run(ctx, nil, t.Bin, "status", "--json", "--peers=false")
	var st struct {
		BackendState string
		Self         *struct {
			DNSName   string
			KeyExpiry *time.Time
		}
	}
	// a signed-out Tailscale may answer the JSON and still end with an error: the JSON says more
	if jerr := json.Unmarshal([]byte(out), &st); jerr != nil || st.BackendState == "" {
		if err == nil {
			err = errors.New("its answer could not be read")
		}
		return Node{}, fmt.Errorf("tailscale status: %w", err)
	}
	n := Node{State: st.BackendState}
	if st.Self != nil {
		n.Host = strings.ToLower(strings.TrimSuffix(st.Self.DNSName, "."))
		if st.Self.KeyExpiry != nil {
			n.KeyExpiry = *st.Self.KeyExpiry
		}
	}
	return n, nil
}

// Funnel is what Tailscale publishes on port 443, the only one Claude connects to.
type Funnel struct {
	// Target is where requests for the whole address go, "" when nothing is there.
	Target string
	// Public: the internet reaches it, not only the owner's own devices.
	Public bool
	// Other: port 443 is used, for something that is not one plain target.
	Other bool
}

// published is everything Tailscale publishes from this computer, by name and port.
type published struct {
	TCP map[string]struct{ TCPForward string }
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
	AllowFunnel map[string]bool
}

func (t Tailscale) published(ctx context.Context) (c published, err error) {
	out, err := t.Run(ctx, nil, t.Bin, "funnel", "status", "--json")
	if err == nil && strings.TrimSpace(out) != "" {
		err = json.Unmarshal([]byte(out), &c)
	}
	if err != nil {
		return c, fmt.Errorf("tailscale funnel status: %w", err)
	}
	return c, nil
}

// leadsTo names what is published that goes to port, whatever name this computer had when it was opened, and says whether
// port 443 can be taken off whole: it holds that and nothing else.
func (c published) leadsTo(port int) (at []string, whole443 bool) {
	mixed := false
	for name, w := range c.Web {
		for path, h := range w.Handlers {
			on443 := strings.HasSuffix(name, ":443")
			switch {
			case isTarget(h.Proxy, port):
				at, whole443 = append(at, name+path), whole443 || on443
			case on443:
				mixed = true
			}
		}
	}
	for p, f := range c.TCP {
		if isTarget("http://"+f.TCPForward, port) {
			at = append(at, "port "+p)
		}
	}
	slices.Sort(at)
	return at, whole443 && !mixed
}

// Funnel reads what is published now for host.
func (t Tailscale) Funnel(ctx context.Context, host string) (Funnel, error) {
	c, err := t.published(ctx)
	if err != nil {
		return Funnel{}, err
	}
	at := net.JoinHostPort(host, "443")
	f := Funnel{Public: c.AllowFunnel[at]}
	web := c.Web[at].Handlers
	f.Target = web["/"].Proxy
	_, tcp := c.TCP["443"]
	f.Other = (tcp || len(web) > 0) && (f.Target == "" || len(web) > 1)
	return f, nil
}

func target(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// isTarget is whether an address is that port of this computer, by either of its names.
func isTarget(to string, port int) bool {
	return strings.Replace(to, "http://localhost:", "http://127.0.0.1:", 1) == target(port)
}

var (
	// ErrTaken: something else is already published at the address.
	ErrTaken = errors.New("something else is already published at this address")
	// ErrNotAllowed: Tailscale did not open it, because the owner has not said yes in its page.
	ErrNotAllowed = errors.New("Tailscale has not opened the address: it waits for your yes in the page it named")
	// ErrShared: port 443 publishes something that is not Kedalio's too, or Kedalio is published in a way it did not make.
	ErrShared = errors.New("nothing was touched, because Tailscale also publishes something that is not Kedalio's, or Kedalio in a way it does not use. What leads to Kedalio")
	// ErrNeedsOperator: on Linux only root, or the user root named, may change what is published.
	ErrNeedsOperator = errors.New("Tailscale takes orders only from the administrator of this computer")
)

// Open publishes port of this computer at host, over https, until Close: Tailscale keeps it across restarts. live gets
// what Tailscale says while it waits for the owner's yes in the browser. The program's exit code is not trusted: it is
// 0 also when it only printed the page to open, so what is published is read back.
func (t Tailscale) Open(ctx context.Context, host string, port int, live io.Writer) error {
	now, err := t.Funnel(ctx, host)
	if err != nil {
		return err
	}
	if isTarget(now.Target, port) && now.Public && !now.Other {
		return nil
	}
	if now.Other || (now.Target != "" && !isTarget(now.Target, port)) {
		return ErrTaken
	}
	if _, err := t.Run(ctx, live, t.Bin, "funnel", "--bg", "--yes", strconv.Itoa(port)); err != nil {
		if denied(err) {
			return ErrNeedsOperator
		}
		return fmt.Errorf("tailscale funnel: %w", err)
	}
	if now, err = t.Funnel(ctx, host); err != nil {
		return err
	}
	if now.Target != target(port) || !now.Public {
		return ErrNotAllowed
	}
	return nil
}

// Close takes the address off the internet, only if what is published is ours, and reads back that nothing leads to port.
func (t Tailscale) Close(ctx context.Context, port int) error {
	now, err := t.published(ctx)
	if err != nil {
		return err
	}
	at, whole443 := now.leadsTo(port)
	if len(at) == 0 {
		return nil
	}
	if !whole443 {
		return fmt.Errorf("%w: %s", ErrShared, strings.Join(at, ", "))
	}
	if _, err := t.Run(ctx, nil, t.Bin, "funnel", "--https=443", "off"); err != nil {
		if denied(err) {
			return ErrNeedsOperator
		}
		return fmt.Errorf("tailscale funnel off: %w", err)
	}
	if now, err = t.published(ctx); err != nil {
		return err
	}
	if at, _ := now.leadsTo(port); len(at) > 0 {
		return fmt.Errorf("tailscale still publishes %s", strings.Join(at, ", "))
	}
	return nil
}

// Rename gives this computer another name in Tailscale, which is the first word of its address.
func (t Tailscale) Rename(ctx context.Context, name string) error {
	if _, err := t.Run(ctx, nil, t.Bin, "set", "--hostname="+name); err != nil {
		if denied(err) {
			return ErrNeedsOperator
		}
		return fmt.Errorf("tailscale set: %w", err)
	}
	return nil
}

func denied(err error) bool { return strings.Contains(strings.ToLower(err.Error()), "access denied") }

// ValidName is whether s can be the first word of an address: a DNS label.
func ValidName(s string) bool {
	if s == "" || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
