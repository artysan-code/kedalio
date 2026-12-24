package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"kedalio/core/identity"
	"kedalio/core/online"
	"kedalio/core/update"
)

const onlineUsage = `Usage: kedalio-core online [command]

  online            let Claude on the web and on your phone use the memory on this computer
  online status     is it open, at which address, and does it answer
  online off        close it; the memory stays here
  online pack FILE | online unpack FILE     carry the whole memory to another computer (- is a pipe)

Every command takes -data FOLDER. docs/online.md explains each step.
`

// onlineEnv is what `online` touches outside the data folder, so that a test can stand in for all of it.
type onlineEnv struct {
	out io.Writer
	in  *bufio.Reader
	// tty: a person reads and answers. Without one nothing is asked and no code is printed (see noTerminalError).
	tty bool
	// ssh: the owner is not sitting at this computer, which is then most likely a server.
	ssh bool
	// quiet keeps the core's log out of the walk.
	quiet   bool
	goos    string
	user    string
	program string
	run     online.Exec
	look    func(string) (string, error)
	exists  func(string) bool
	service online.Service
	checker online.Checker
	// rehearsal is set when the check does not go through the internet (see realOnlineEnv).
	rehearsal bool
	// poll is the pause between two looks at something the owner or the internet is doing; patience, for how long.
	poll, patience time.Duration
	// warmup is how long Tailscale may say it is starting before it is taken for signed out.
	warmup time.Duration
}

func realOnlineEnv() *onlineEnv {
	home, _ := os.UserHomeDir()
	program, _ := os.Executable()
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil && runtime.GOOS != "windows" {
		name = u.Username
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	isTTY := func(f *os.File) bool { st, _ := f.Stat(); return st != nil && st.Mode()&os.ModeCharDevice != 0 }
	dial := (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	e := &onlineEnv{
		quiet: true, ssh: os.Getenv("SSH_CONNECTION") != "",
		out: os.Stdout, in: bufio.NewReader(os.Stdin), tty: isTTY(os.Stdin) && isTTY(os.Stdout),
		goos: runtime.GOOS, user: name, program: program,
		run: online.RunProgram, look: exec.LookPath, exists: exists,
		service: online.Service{GOOS: runtime.GOOS, Home: home, ConfigHome: os.Getenv("XDG_CONFIG_HOME"), UID: os.Getuid(), Run: online.RunProgram},
		checker: online.Checker{Lookup: online.PublicLookup, Dial: dial},
		poll:    3 * time.Second, patience: 10 * time.Minute, warmup: 30 * time.Second,
	}
	// For a rehearsal with a pretend tunnel on this computer: where port 443 of the address is. The answer is then said
	// not to come from outside, so nobody takes it for the real check.
	if to := os.Getenv("KEDALIO_ONLINE_REHEARSAL"); to != "" {
		e.rehearse(to)
	}
	return e
}

func (e *onlineEnv) rehearse(to string) {
	e.rehearsal, e.poll = true, 200*time.Millisecond
	e.checker = online.Checker{
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !strings.HasSuffix(addr, ":443") {
				return nil, errors.New("nothing there")
			}
			return (&net.Dialer{}).DialContext(ctx, network, to)
		},
	}
}

func (e *onlineEnv) say(format string, a ...any) { fmt.Fprintf(e.out, format+"\n", a...) }

// step is a numbered line of the walk.
func (e *onlineEnv) step(n int, what, found string) { e.say("%d/5  %-13s %s", n, what, found) }

// until tries again until done, an error, or the end of the patience. It is how the owner never has to say «I did it».
func (e *onlineEnv) until(ctx context.Context, try func() (done bool, err error)) error {
	ctx, cancel := context.WithTimeout(ctx, e.patience)
	defer cancel()
	for {
		if done, err := try(); done || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.poll):
		}
	}
}

func runOnline(ctx context.Context, args []string, e *onlineEnv) error {
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("online", flag.ContinueOnError)
	fs.SetOutput(e.out)
	fs.Usage = func() { fmt.Fprint(e.out, onlineUsage); fs.PrintDefaults() }
	data := fs.String("data", env("DATA", ""), "folder of the database; empty: the one Claude uses on this computer")
	var o openOptions
	if cmd == "" {
		fs.StringVar(&o.url, "url", "", "an https address you already have, with your own proxy or tunnel in front (no Tailscale)")
		fs.StringVar(&o.header, "client-ip-header", "x-forwarded-for", "with -url: the header your proxy writes the visitor's address in (cf-connecting-ip for Cloudflare)")
		fs.BoolVar(&o.here, "here", false, "stay in this terminal instead of running in the background: closing it closes the address")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if update.Contained() && cmd != "pack" && cmd != "unpack" {
		return errors.New("this Kedalio runs in a container, where the address is set in compose.yaml: see docs/claude-ai-connector.md")
	}
	if geteuid() == 0 && cmd != "pack" && cmd != "unpack" {
		return errors.New("do not run this as root: what the internet reaches should run as a normal user, the one who owns the memory")
	}
	if *data == "" {
		home, _ := os.UserHomeDir()
		cfg, _ := os.UserConfigDir()
		var err error
		if *data, err = defaultDataDir(runtime.GOOS, home, cfg, os.Getenv("XDG_DATA_HOME")); err != nil {
			return err
		}
	}
	// the service starts in another folder
	abs, err := filepath.Abs(*data)
	if err != nil {
		return err
	}
	want := 0
	if cmd == "pack" || cmd == "unpack" {
		want = 1
	}
	if fs.NArg() != want {
		fs.Usage()
		return errors.New("that is not how this command is written")
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cmd != "serve" && e.quiet {
		// what a person reads here is written for them; the core's log is for the service
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	}
	switch cmd {
	case "":
		return e.open(ctx, abs, o)
	case "status":
		return e.status(ctx, abs)
	case "off":
		return e.off(ctx, abs)
	case "serve": // what the service runs; not in the usage, because nobody types it
		return e.serve(ctx, abs, nil)
	case "pack":
		return e.pack(ctx, abs, fs.Arg(0))
	case "unpack":
		return e.unpack(ctx, abs, fs.Arg(0))
	}
	fs.Usage()
	return fmt.Errorf("unknown command: online %s", cmd)
}

type openOptions struct {
	url, header string
	here        bool
}

// access is who can already sign in.
type access struct {
	passkeys int
	clients  []identity.ClientInfo
}

func readAccess(ctx context.Context, data string) (access, error) {
	var a access
	d, err := openData(data)
	if err != nil {
		return a, err
	}
	defer d.Close()
	if err := identity.Migrate(ctx, d); err != nil {
		return a, err
	}
	if a.passkeys, err = identity.NewPasskeys(d, identity.Site{}).Count(ctx); err != nil {
		return a, err
	}
	// approved ones only: anybody may register under any name
	a.clients, err = identity.NewAuth(d, "").ApprovedClients(ctx)
	return a, err
}

func (a access) cloud() int {
	n := 0
	for _, c := range a.clients {
		if c.Remote && c.Active > 0 {
			n++
		}
	}
	return n
}

func (e *onlineEnv) open(ctx context.Context, data string, o openOptions) error {
	e.say("This lets Claude on the web and on your phone use the memory on this computer.\n")

	if !e.exists(filepath.Join(data, "core.db")) {
		return fmt.Errorf("there is no memory in %s yet: connect Claude on this computer first (docs/local.md), or say where it is with -data", data)
	}
	who, err := readAccess(ctx, data)
	if err != nil {
		return err
	}
	set, err := online.Load(data)
	if err != nil {
		return err
	}
	e.step(1, "Your memory", data+" (it stays here)")

	next := set
	next.IPHeader = "x-forwarded-for"
	var ts online.Tailscale
	if o.url != "" {
		if next.Address, err = online.CleanAddress(o.url); err != nil {
			return err
		}
		next.Way, next.IPHeader = online.WayOwn, o.header
		e.step(2, "The way in", "your own https address")
	} else {
		next.Way = online.WayTailscale
		var node online.Node
		if ts, node, err = e.tailscale(ctx); err != nil {
			return err
		}
		if set.Address == "" && e.tty {
			if node, err = e.name(ctx, ts, node); err != nil {
				return err
			}
		}
		next.Address = "https://" + node.Host
		defer func() { e.expiry(node) }()
	}
	if set.Address != "" && set.Address != next.Address && who.passkeys > 0 {
		return e.moved(set, next)
	}
	e.step(3, "Your address", next.Address)

	if next.Port == 0 {
		if next.Port, err = freePort(); err != nil {
			return err
		}
	}
	next.Open, next.Since = true, time.Now().UTC().Truncate(time.Second)
	next.Service = !o.here
	if next.Service {
		if err := e.service.Available(ctx); err != nil {
			next.Service = false
		}
	}
	if err := next.Save(data); err != nil {
		return err
	}
	// from here on something may be open: whatever goes wrong, it does not stay open unsaid
	closeAll := func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := e.closeWay(cctx, data, next); err != nil {
			e.say("\nIt may still be open: %v\nRun `kedalio-core online off`.", err)
		} else {
			e.say("\nClosed again: nothing of this computer is reachable from the internet.")
		}
	}

	served := make(chan error, 1)
	if next.Service {
		if err := e.service.Start(ctx, e.program, data); err != nil {
			closeAll()
			if errors.Is(err, online.ErrOtherMemory) {
				err = fmt.Errorf("%w: there is room for one. Close that one first (`kedalio-core online off` with its -data), or use another computer", err)
			}
			return err
		}
		if e.ssh {
			changed, err := e.service.Stay(ctx)
			if err != nil {
				e.say("     This looks like a server. So that it goes on when you leave it, run once:\n       sudo loginctl enable-linger %s", e.user)
			}
			if changed {
				next.Stays = true
				if err := next.Save(data); err != nil {
					closeAll()
					return err
				}
			}
		}
	} else {
		sctx, stopServer := context.WithCancel(ctx)
		defer stopServer()
		ready := make(chan struct{})
		go func() { served <- e.serve(sctx, data, ready) }()
		select {
		case <-ready:
		case err := <-served:
			return err
		}
	}
	if next.Way == online.WayTailscale {
		e.step(4, "Opening", "through Tailscale")
		if err := e.openFunnel(ctx, ts, next); err != nil {
			closeAll()
			return err
		}
	} else {
		e.step(4, "Opening", fmt.Sprintf("point your proxy or tunnel to http://127.0.0.1:%d", next.Port))
	}

	from := "from the internet (a new address can take ten minutes)"
	if e.rehearsal {
		from = "REHEARSAL: against a pretend tunnel, not from the internet"
	}
	e.step(5, "Checking", from)
	if err := e.check(ctx, next); err != nil {
		closeAll()
		return err
	}
	e.say("\nOpen: %s\nOnly who signs in as you gets in, and only while this computer is on and awake.\nClose it whenever you like: kedalio-core online off", next.Address)
	if err := e.welcome(ctx, data, next); err != nil && ctx.Err() == nil {
		return err
	}
	if next.Service {
		return nil
	}
	if ctx.Err() == nil {
		e.say("\nKeep this window open: closing it, or Ctrl-C, closes the address.")
		select {
		case <-ctx.Done():
		case err = <-served:
		}
	}
	closeAll()
	return err
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:8787")
	if err != nil {
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return 0, err
		}
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// tailscale finds Tailscale signed in, telling the owner what is missing and going on by itself when it is there.
func (e *onlineEnv) tailscale(ctx context.Context) (online.Tailscale, online.Node, error) {
	ts := online.Tailscale{Run: e.run}
	var node online.Node
	told := ""
	began := time.Now()
	err := e.until(ctx, func() (bool, error) {
		need := ""
		if ts.Bin = online.FindTailscale(e.goos, e.look, e.exists); ts.Bin == "" {
			need = "Tailscale gives this computer an https address of its own, free for personal use. It is not here yet.\n\n"
			if e.goos == "linux" {
				need += "     In another terminal:\n       curl -fsSL https://tailscale.com/install.sh | sh\n       sudo tailscale up --operator=" + e.user +
					"\n     The second prints a link: open it and sign in (or sign up)."
			} else {
				need += "     Install it from https://tailscale.com/download, open it and sign in (or sign up)."
			}
		} else {
			var err error
			node, err = ts.Node(ctx)
			// after a restart of the computer it needs some seconds: that is not a missing sign-in
			if err == nil && (node.State == "Starting" || node.State == "NoState") && time.Since(began) < e.warmup {
				return false, nil
			}
			switch {
			case err != nil:
				need = "Tailscale is installed but does not answer: open the Tailscale app"
				if e.goos == "linux" {
					need = "Tailscale is installed but does not answer. In another terminal:\n       sudo systemctl enable --now tailscaled"
				}
			case node.State != "Running":
				need = "Tailscale is here but not signed in: open the Tailscale app and sign in"
				if e.goos == "linux" {
					need = "Tailscale is here but not signed in. In another terminal:\n       sudo tailscale up --operator=" + e.user +
						"\n     It prints a link: open it and sign in."
				}
			case node.Host == "":
				need = "Tailscale gives this computer no name: turn on MagicDNS at https://login.tailscale.com/admin/dns"
			}
		}
		if need == "" {
			return true, nil
		}
		if !e.tty {
			return false, errors.New(need + "\n     Then run the same command again.")
		}
		if need != told {
			told = need
			e.step(2, "The way in", need)
			e.say("\n     I go on by myself when that is done.")
		}
		return false, nil
	})
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("still waiting for Tailscale: nothing was opened. Run the same command again when it is ready")
	}
	if err == nil {
		e.step(2, "The way in", "Tailscale, signed in")
	}
	return ts, node, err
}

// name lets the owner choose the first word of the address before it is for good.
func (e *onlineEnv) name(ctx context.Context, ts online.Tailscale, node online.Node) (online.Node, error) {
	first, rest, _ := strings.Cut(node.Host, ".")
	e.say("\n     Your address will be https://%s\n     It cannot change later without connecting everything again, and anybody can read it.", node.Host)
	for {
		fmt.Fprintf(e.out, "     Press Enter to keep %q, or type another name for this computer: ", first)
		line, err := e.in.ReadString('\n')
		if err != nil {
			return node, errors.New("stopped: nothing was opened")
		}
		want := strings.ToLower(strings.TrimSpace(line))
		if want == "" || want == first {
			e.say("")
			return node, nil
		}
		if !online.ValidName(want) {
			e.say("     Letters, digits and hyphens only.")
			continue
		}
		if err := ts.Rename(ctx, want); err != nil {
			if errors.Is(err, online.ErrNeedsOperator) {
				return node, e.operator()
			}
			return node, err
		}
		err = e.until(ctx, func() (bool, error) {
			var err error
			node, err = ts.Node(ctx)
			now, _, _ := strings.Cut(node.Host, ".")
			// a name another of the owner's computers has gets a number
			return err == nil && (now == want || strings.HasPrefix(now, want+"-")), err
		})
		if err != nil {
			return node, fmt.Errorf("the name did not change to %s.%s: %w", want, rest, err)
		}
		e.say("")
		return node, nil
	}
}

func (e *onlineEnv) operator() error {
	return fmt.Errorf("%w. Let your user do it, once:\n  sudo tailscale set --operator=%s\nThen run the same command again", online.ErrNeedsOperator, e.user)
}

// moved explains an address that is no longer the one the passkeys belong to.
func (e *onlineEnv) moved(was, now online.Settings) error {
	how := "give this computer its old name back:\n  tailscale set --hostname=" + strings.Split(was.Host(), ".")[0]
	if was.Way == online.WayOwn {
		how = "use it again:\n  kedalio-core online -url " + was.Address
	}
	return fmt.Errorf("your address was %s and would now be %s.\nYour passkey works only at the old one, so nothing was opened. To keep it, %s\n"+
		"To start over at the new one, take the passkeys away first (`kedalio-core passkeys list`), then run this again", was.Address, now.Address, how)
}

// asks shows what Tailscale says while it waits for the owner (a sentence and a page to open), and not its report once
// the address is open: the step after says that better.
type asks struct {
	e          *onlineEnv
	said, done bool
}

func (a *asks) Write(p []byte) (int, error) {
	for line := range strings.Lines(string(p)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Available ") {
			a.done = true
		}
		if a.done || line == "" || line == "Success." {
			continue
		}
		if !a.said {
			a.said = true
			a.e.say("     Tailscale asks for your yes, once. I go on by myself after it:\n")
		}
		a.e.say("       %s", line)
	}
	return len(p), nil
}

func (e *onlineEnv) openFunnel(ctx context.Context, ts online.Tailscale, set online.Settings) error {
	told := false
	err := e.until(ctx, func() (bool, error) {
		var live io.Writer
		if !told {
			live = &asks{e: e}
		}
		err := ts.Open(ctx, set.Host(), set.Port, live)
		if errors.Is(err, online.ErrNotAllowed) {
			// it printed its page and left without waiting: look again until the owner has said yes there
			told = true
			return false, nil
		}
		return err == nil, err
	})
	switch {
	case errors.Is(err, online.ErrNeedsOperator):
		return e.operator()
	case errors.Is(err, online.ErrTaken):
		return fmt.Errorf("%w (see `tailscale funnel status`). Kedalio does not touch it: free it, or use another computer", err)
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("no yes came from Tailscale's page above, so nothing was opened. Run the same command again")
	}
	return err
}

func (e *onlineEnv) check(ctx context.Context, set online.Settings) error {
	var last error
	said := map[string]bool{}
	waiting := false
	err := e.until(ctx, func() (bool, error) {
		last = e.checker.Check(ctx, set, func(ok string) {
			if !said[ok] {
				said[ok] = true
				e.say("     ok  %s", ok)
			}
		})
		var unsafe online.UnsafeError
		if errors.As(last, &unsafe) {
			return false, fmt.Errorf("it opened in a way that is not safe: %w", last)
		}
		if last != nil && !waiting {
			waiting = true
			e.say("     ..  not yet: %v. Still trying", last)
		}
		return last == nil, nil
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("after %s it still does not work from outside: %w", e.patience, last)
	}
	return err
}

// welcome is what only the owner can do: the passkey first, while nobody else has a way in, then Claude.
func (e *onlineEnv) welcome(ctx context.Context, data string, set online.Settings) error {
	who, err := readAccess(ctx, data)
	if err != nil {
		return err
	}
	if e.exists(filepath.Join(data, "first-run.txt")) {
		e.say("\nBefore you forget: %s holds your recovery code. Copy it to a password manager and delete the file.", filepath.Join(data, "first-run.txt"))
	}
	if who.passkeys == 0 {
		if !e.tty {
			e.say("\nNext, in your own terminal (not through an assistant): kedalio-core online\nIt gives you the code that makes your passkey, then tells you what to paste in Claude.")
			return nil
		}
		if err := e.passkey(ctx, data, set); err != nil {
			return err
		}
	}
	if n := who.cloud(); n > 0 {
		e.say("\nClaude is already connected. Nothing else to do.")
		return nil
	}
	// the page and the words of Claude's own help (support.claude.com, article 11175166)
	e.say("\nLast step, in Claude: open https://claude.ai/customize/connectors\n"+
		"  Press «+ Add», «Add custom connector», and paste\n\n    %s/mcp\n\n"+
		"  Then Continue, Add, Connect, leaving the rest as Claude fills it in, and use your passkey, this once. Claude on your phone has it from then on: same account, nothing to install.", set.Address)
	if !e.tty {
		return nil
	}
	e.say("\nWaiting for Claude (Ctrl-C if you do it later; the address stays open)")
	err = e.until(ctx, func() (bool, error) {
		who, err := readAccess(ctx, data)
		return who.cloud() > 0, err
	})
	if err == nil {
		e.say("Connected. Ask Claude on the web: «where were we?»")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

func (e *onlineEnv) passkey(ctx context.Context, data string, set online.Settings) error {
	d, err := openData(data)
	if err != nil {
		return err
	}
	defer d.Close()
	code, err := identity.NewAuth(d, "").NewPairCode(ctx, identity.PurposePairPasskey, identity.ScopeFull)
	if err != nil {
		return err
	}
	e.say("\nNow your passkey: the fingerprint, face or PIN that opens your memory from the web. Nobody can guess it.\n"+
		"  Open   %s/setup\n  Type   %s\n  (10 minutes, one use. Give it to nobody, not even an assistant.\n  The page also names a command to run: skip it, this is the code it gives.)\n\nWaiting for your passkey", set.Address, code.Code)
	keys := identity.NewPasskeys(d, identity.Site{})
	err = e.until(ctx, func() (bool, error) {
		n, err := keys.Count(ctx)
		return n > 0, err
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the code expired. The address is open but has no passkey: run `kedalio-core online` again for a new code")
	}
	if err == nil {
		e.say("Your passkey is made.")
	}
	return err
}

// expiry warns about the one thing that would close the address by itself, months from now.
func (e *onlineEnv) expiry(n online.Node) {
	if n.KeyExpiry.IsZero() {
		return
	}
	e.say("\nOne thing for later: on %s Tailscale asks this computer to sign in again, and the address stops until you do.\n"+
		"To avoid it: https://login.tailscale.com/admin/machines, this computer, «Disable key expiry».", n.KeyExpiry.Format("2 January 2006"))
}

func (e *onlineEnv) status(ctx context.Context, data string) error {
	set, err := online.Load(data)
	if err != nil {
		return err
	}
	if !set.Open {
		e.say("Closed: the memory in %s is reachable from this computer only.", data)
		if set.Address != "" {
			e.say("`kedalio-core online` opens it again at %s.", set.Address)
		}
		return nil
	}
	who, err := readAccess(ctx, data)
	if err != nil {
		return err
	}
	e.say("Open since %s: %s\nPasskeys: %d. Connected apps: %d (`kedalio-core clients -data %s list`).",
		set.Since.Local().Format("2 January 2006 15:04"), set.Address, who.passkeys, len(who.clients), data)
	if set.Way == online.WayTailscale {
		if ts := (online.Tailscale{Run: e.run, Bin: online.FindTailscale(e.goos, e.look, e.exists)}); ts.Bin != "" {
			if n, err := ts.Node(ctx); err == nil {
				defer e.expiry(n)
			}
		}
	}
	if e.rehearsal {
		e.say("REHEARSAL: against a pretend tunnel, not from the internet")
	}
	if err := e.checker.Check(ctx, set, func(ok string) { e.say("  ok  %s", ok) }); err != nil {
		return fmt.Errorf("it should be open, but %w.\n`kedalio-core online` puts it right, `%s` says more", err, e.service.Logs(data))
	}
	return nil
}

// closeWay closes the way in, then the server behind it, and tries both whatever the first says.
func (e *onlineEnv) closeWay(ctx context.Context, data string, set online.Settings) error {
	var errs error
	if set.Way == online.WayTailscale {
		if bin := online.FindTailscale(e.goos, e.look, e.exists); bin != "" {
			errs = online.Tailscale{Run: e.run, Bin: bin}.Close(ctx, set.Host(), set.Port)
			if errors.Is(errs, online.ErrNeedsOperator) {
				errs = e.operator()
			}
		}
	}
	if set.Service {
		errs = errors.Join(errs, e.service.Stop(ctx, data))
	}
	if set.Stays {
		errs = errors.Join(errs, e.service.Leave(ctx))
	}
	set.Open, set.Stays = false, false
	return errors.Join(errs, set.Save(data))
}

func (e *onlineEnv) off(ctx context.Context, data string) error {
	set, err := online.Load(data)
	if err != nil {
		return err
	}
	if set.Address == "" {
		e.say("It was never open: the memory in %s is reachable from this computer only.", data)
		return nil
	}
	if err := e.closeWay(ctx, data, set); err != nil {
		return fmt.Errorf("not everything was closed: %w", err)
	}
	if !e.checker.Gone(ctx, set) {
		return fmt.Errorf("%s still answers: another Kedalio runs on this memory (a terminal with `kedalio-core online -here`?)", set.Address)
	}
	e.say("Closed: %s no longer leads here. The memory stays in %s and Claude on this computer goes on as before.\n"+
		"Your passkey and connected apps are kept: `kedalio-core online` opens it again at the same address.", set.Address, data)
	return nil
}
