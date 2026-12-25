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
	// at is what a suggested `online` command needs to find the same memory: empty, or « -data FOLDER».
	at string
	// rehearsal is set when the check does not go through the internet (see rehearse).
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
	if rehearse != nil {
		rehearse(e)
	}
	return e
}

// rehearse is set only in a program built for the rehearsal (online_rehearsal.go): what people install always checks
// from the internet.
var rehearse func(*onlineEnv)

// shellQuote is a path as a terminal takes it.
func shellQuote(p string) string {
	if strings.IndexFunc(p, func(c rune) bool {
		return !(c == '/' || c == '.' || c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z')
	}) < 0 {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// cmd is an `online` command as the owner can paste it: with the folder, when it is not the usual one.
func (e *onlineEnv) cmd(rest string) string { return "kedalio-core online" + rest + e.at }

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
	given := *data != "" && *data != os.Getenv("KEDALIO_CORE_DATA")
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
	if given {
		e.at = " -data " + shellQuote(abs)
	}
	want := 0
	if cmd == "pack" || cmd == "unpack" {
		want = 1
	}
	if fs.NArg() != want {
		fs.Usage()
		return errors.New("that is not how this command is written")
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP) // SIGHUP: the terminal was closed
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
		if who.passkeys == 0 && e.tty { // until there is one the address can still change
			if node, err = e.name(ctx, ts, node); err != nil {
				return err
			}
		}
		next.Address = "https://" + node.Host
		defer func() { e.expiry(node) }()
	}
	if set.Address != "" && set.Address != next.Address && who.passkeys > 0 {
		return e.moved(data, set, next)
	}
	e.step(3, "Your address", next.Address)

	next.Service = !o.here && e.service.Available(ctx) == nil
	// what was open in another way is closed first, or nobody would remember to
	if set.Open && (set.Way != next.Way || set.Address != next.Address || set.IPHeader != next.IPHeader || (set.Service && !next.Service)) {
		if err := e.closeWay(ctx, data, set); err != nil {
			return fmt.Errorf("%s is still open in another way, and closing it did not work: %w", set.Address, err)
		}
	}
	if next.Port == 0 {
		if next.Port, err = freePort(); err != nil {
			return err
		}
	}
	next.Run = online.NewKey()
	next.Open, next.Since = true, time.Now().UTC().Truncate(time.Second)
	if err := next.Save(data); err != nil {
		return err
	}
	// from here on something may be open: whatever goes wrong, it does not stay open unsaid
	if set.Open && !set.Service {
		// a terminal may hold it open: its server reads that this run is in charge, and frees the port
		wctx, cancel := context.WithTimeout(ctx, 3*e.poll+2*time.Second)
		for online.Running(wctx, set) && wctx.Err() == nil {
			time.Sleep(e.poll / 4)
		}
		cancel()
	}
	closed := false
	closeAll := func() {
		if closed {
			return
		}
		closed = true
		if now, err := online.Load(data); err == nil && now.Run != next.Run {
			e.say("\nThis window no longer holds it: `kedalio-core online` was run again after it. See `%s`.", e.cmd(" status"))
			return
		}
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := e.closeWay(cctx, data, next); err != nil {
			e.say("\nIt may still be open: %v\nRun `%s`.", err, e.cmd(" off"))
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
			// something else has the port: the settings go back as they were
			return errors.Join(err, set.Save(data))
		}
		// whatever ends this window's walk also ends what it opened
		defer closeAll()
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
	e.say("\nOpen: %s\nOnly who signs in as you gets in, and only while this computer is on and awake: after a sleep it comes back by itself.\nClose it whenever you like: %s", next.Address, e.cmd(" off"))
	if err := e.welcome(ctx, data, next); err != nil && ctx.Err() == nil {
		return err
	}
	if next.Service {
		e.say("\nYou can close this window: the address stays open, also after a restart once you are signed in to this computer,\nuntil you run %s", e.cmd(" off"))
		return nil
	}
	if ctx.Err() == nil {
		e.say("\nKeep this window open: closing it, or Ctrl-C, closes the address.")
		select {
		case <-ctx.Done():
		case err = <-served:
		}
	}
	return err
}

// onlinePort is not a port programs usually take: Tailscale goes on publishing it if this computer loses power while
// `-here` runs, and what answers there next would be on the internet.
const onlinePort = "28787"

func freePort() (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", onlinePort))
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
					"\n     The second prints a link: open it and sign in (or sign up). Use this line, not the one the installer shows.\n     Both may ask for this computer's password."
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
	e.say("\n     Your address will be https://%s\n     It cannot change later without connecting everything again, and anybody can see the name\n     (not what is in your memory): choose one without your own name in it if you prefer.", node.Host)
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
func (e *onlineEnv) moved(data string, was, now online.Settings) error {
	how := "give this computer its old name back:\n  tailscale set --hostname=" + strings.Split(was.Host(), ".")[0]
	if was.Way == online.WayOwn {
		how = "use it again:\n  " + e.cmd(" -url "+was.Address)
	}
	return fmt.Errorf("your address was %s and would now be %s.\nYour passkey works only at the old one, so nothing was opened. To keep it, %s\n"+
		"To start over at the new one, take the passkeys away first (`kedalio-core passkeys -data %s list`), then run this again", was.Address, now.Address, how, shellQuote(data))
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
			a.e.say("     Tailscale asks your permission, once, to open this one address (it calls that «Funnel»).\n"+
				"     What strangers can reach is the sign-in page of your Kedalio: not your files, not your memory.\n"+
				"     To undo it at any time: %s\n     Open the page it names and say yes. I go on by myself:\n", a.e.cmd(" off"))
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
	if err == nil && told {
		e.say("\n     ok  Tailscale opened the address")
	}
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
		}, func(warn string) { e.say("     !!  %s", warn) })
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
		show := "cat"
		if e.goos == "windows" {
			show = "type"
		}
		e.say("\nBefore you forget: your recovery code. If this computer breaks, a backup opens only with it, and nobody can give it back to you.\n"+
			"  It is in %s\n  To read it, in another terminal: %s %s\n  Copy the code on paper or in a password manager, then delete that one file.", filepath.Join(data, "first-run.txt"), show, shellQuote(filepath.Join(data, "first-run.txt")))
	}
	if who.passkeys == 0 {
		if !e.tty {
			e.say("\nNext, in your own terminal (not through an assistant): %s\nIt gives you the code that makes your passkey, then tells you what to paste in Claude.", e.cmd(""))
			return nil
		}
		if err := e.passkey(ctx, data, set); err != nil {
			return err
		}
	}
	if n := who.cloud(); n > 0 {
		e.say("\nClaude is already connected. If a chat does not use it: the «+» beside the message, «Connectors», turn Kedalio on.")
		return nil
	}
	// the page and the words of Claude's own help (support.claude.com, article 11175166)
	e.say("\nLast step, in Claude: open https://claude.ai/customize/connectors\n"+
		"  Press «+ Add», «Add custom connector», and paste\n\n    %s/mcp\n\n"+
		"  Then «Continue», leave the sign-in method on OAuth, «Add», and use your passkey when it asks, this once. Claude on your phone has it from then on: same account, nothing to install.", set.Address)
	if !e.tty {
		return nil
	}
	e.say("\nWaiting for Claude (Ctrl-C if you do it later; the address stays open)")
	err = e.until(ctx, func() (bool, error) {
		who, err := readAccess(ctx, data)
		return who.cloud() > 0, err
	})
	if err == nil {
		e.say("Connected. In a chat press the «+» beside the message, «Connectors», turn Kedalio on, and ask: «where were we?»")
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
		"  Open   %s/setup\n  Type   %s\n  (10 minutes, one use. Give it to nobody, not even an assistant.)\n\nWaiting for your passkey", set.Address, code.Code)
	keys := identity.NewPasskeys(d, identity.Site{})
	err = e.until(ctx, func() (bool, error) {
		n, err := keys.Count(ctx)
		return n > 0, err
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the code expired. Run `%s` again for a new code", e.cmd(""))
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
			e.say("`%s` opens it again at %s.", e.cmd(""), set.Address)
		}
		return nil
	}
	who, err := readAccess(ctx, data)
	if err != nil {
		return err
	}
	e.say("Open since %s: %s\nPasskeys: %d. Connected apps: %d (`kedalio-core clients -data %s list`).",
		set.Since.Local().Format("2 January 2006 15:04"), set.Address, who.passkeys, len(who.clients), shellQuote(data))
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
	err = e.checker.Check(ctx, set, func(ok string) { e.say("  ok  %s", ok) }, func(warn string) { e.say("  !!  %s", warn) })
	var unsafe online.UnsafeError
	if errors.As(err, &unsafe) {
		return errors.Join(fmt.Errorf("it was open in a way that is not safe, so it is being closed: %w", err), e.closeWay(ctx, data, set))
	}
	if err != nil {
		return fmt.Errorf("it should be open, but %w.\n`%s` puts it right, `%s` says more", err, e.cmd(""), e.service.Logs(data))
	}
	return nil
}

// closeWay closes the way in, then the server behind it, and tries both whatever the first says.
func (e *onlineEnv) closeWay(ctx context.Context, data string, set online.Settings) error {
	var errs error
	if set.Way == online.WayTailscale {
		bin := online.FindTailscale(e.goos, e.look, e.exists)
		if bin != "" {
			errs = online.Tailscale{Run: e.run, Bin: bin}.Close(ctx, set.Port)
			if errors.Is(errs, online.ErrNeedsOperator) {
				errs = e.operator()
			}
		} else if set.Open { // closed before, it was read back then
			errs = fmt.Errorf("%s may still be published: the tailscale program, which can take it off, is not found. Put it on your PATH and run `%s` again. "+
				"If you took Tailscale off this computer, remove the computer in its admin console and delete online.json in %s", set.Address, e.cmd(" off"), data)
		}
		if errs != nil && bin != "" {
			errs = fmt.Errorf("%s may still be published: %w\nTo close it by hand: `tailscale funnel status` says what is published, `tailscale funnel --https=443 off` takes off "+
				"all that is on port 443, `tailscale funnel reset` everything, also what is there under an older name of this computer. Then `%s` again", set.Address, errs, e.cmd(" off"))
		}
	}
	// whatever the settings say: a service left behind would go on
	errs = errors.Join(errs, e.service.Stop(ctx, data))
	if set.Stays {
		errs = errors.Join(errs, e.service.Leave(ctx))
	}
	if errs != nil {
		return errs // still open, as far as anybody knows: the settings go on saying so
	}
	set.Open, set.Stays = false, false
	return set.Save(data)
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
	// a server in another terminal reads that it is closed, and ends
	wctx, cancel := context.WithTimeout(ctx, 3*e.poll+2*time.Second)
	defer cancel()
	for online.Running(wctx, set) || e.checker.Answers(wctx, set) {
		select {
		case <-wctx.Done():
			set.Open = true
			return errors.Join(fmt.Errorf("%s still answers: something keeps it running on this computer", set.Address), set.Save(data))
		case <-time.After(e.poll):
		}
	}
	e.say("Closed: %s no longer leads here. The memory stays in %s and Claude on this computer goes on as before.\n"+
		"Your passkey and connected apps are kept: `%s` opens it again at the same address.", set.Address, data, e.cmd(""))
	if set.Way == online.WayTailscale && online.FindTailscale(e.goos, e.look, e.exists) != "" {
		e.say("Tailscale is still installed and signed in, with nothing of Kedalio in it.")
	}
	return nil
}
