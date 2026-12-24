package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"kedalio/core/identity"
	"kedalio/core/update"
)

// passkeyOnlyError is what `pair` answers once there is a passkey (ADR 0013): sentences for the owner, so a type of
// its own and not an error string.
type passkeyOnlyError struct{}

func (passkeyOnlyError) Error() string { return passkeyOnlyText }

const passkeyOnlyText = "This Kedalio has a passkey: codes no longer connect clients or add passkeys. Start from the client " +
	"and use your passkey. If someone asked you for a code, they are trying to get in. Lost your passkey, or never made one? " +
	"See docs/troubleshooting.md."

// noTerminalError is `pair` with its output captured: a code is for the owner's eyes, so it is not printed into a pipe,
// a log or an assistant's tool result.
type noTerminalError struct{ command string }

func (e noTerminalError) Error() string {
	ssh := "ssh -t you@server " + e.command
	if update.Contained() {
		ssh = fmt.Sprintf("ssh -t you@server %q", "cd <folder> && "+e.command)
	}
	return "pair prints a code only for you to read, so it needs a terminal. Run it yourself:\n  " + e.command +
		"\nor from another computer:\n  " + ssh
}

// pairPoll is how often `pair` looks whether its code was typed; a variable so a test need not wait.
var pairPoll = time.Second

// runPair is `kedalio-core pair [-data dir] [-scope read|inbox|full] [-for name | -passkey] [-public-url url]`: it prints the code
// the owner types in the page their app opened (ADR 0014), or at /setup to make the first passkey, and waits to say who
// used it. tty is whether out is a terminal. Ending ctx (Ctrl-C) stops the waiting, not the code.
func runPair(ctx context.Context, args []string, out io.Writer, tty bool) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	scope := fs.String("scope", identity.ScopeFull, "the most the client may get: read, inbox (read, and leave facts in the inbox) or full")
	person := fs.String("for", "", "the name of the person you give the code to, when the app is not yours: what it writes is signed with it")
	passkey := fs.Bool("passkey", false, "a code to make the first passkey at /setup, not to connect an app")
	publicURL := fs.String("public-url", env("PUBLIC_URL", ""), "the origin the core is reached at, to say where to type the code")
	if err := fs.Parse(args); err != nil {
		return err
	}
	given := os.Getenv("KEDALIO_CORE_DATA") != ""
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "data" })
	if !given && !exists(filepath.Join(*data, "core.db")) { // not a server's folder: the memory of this computer
		home, _ := os.UserHomeDir()
		cfg, _ := os.UserConfigDir()
		if own, err := defaultDataDir(runtime.GOOS, home, cfg, os.Getenv("XDG_DATA_HOME")); err == nil && exists(filepath.Join(own, "core.db")) {
			*data = own
		}
	}
	if !identity.ValidScope(*scope) {
		return errors.New("-scope is read, inbox or full")
	}
	forOther := false
	fs.Visit(func(f *flag.Flag) { forOther = forOther || f.Name == "for" })
	if fs.NArg() != 0 || forOther && *passkey {
		return errors.New("usage: kedalio-core pair [-data dir] [-scope read|inbox|full] [-for name | -passkey]")
	}
	// the database is shared with the running core: files made by root could not be opened by the core after
	if geteuid() == 0 {
		return errors.New("do not run this as root (docker compose exec -u root): the core's own user owns the database files")
	}
	if !tty {
		return noTerminalError{here(slices.Concat([]string{"pair"}, args)...)}
	}
	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := identity.Migrate(ctx, d); err != nil {
		return err
	}
	auth := identity.NewAuth(d, "")
	purpose := identity.PurposePair
	if *passkey {
		purpose = identity.PurposePairPasskey
	}
	var code identity.PairCode
	if forOther {
		code, err = auth.NewPairCodeFor(ctx, *scope, *person)
	} else {
		code, err = auth.NewPairCode(ctx, purpose, *scope)
	}
	if errors.Is(err, identity.ErrPasskeyOnly) {
		return passkeyOnlyError{}
	}
	if err != nil {
		return err
	}
	where := "on the page you opened"
	if u := strings.TrimRight(*publicURL, "/"); u != "" {
		if *passkey {
			u += "/setup"
		}
		where = "at " + u
	}
	if forOther {
		fmt.Fprintf(out, "Code: %s (10 minutes, one use), to type %s. Give it only to %s, by voice or in person.\n", code.Code, where, *person)
		fmt.Fprintf(out, "%s will read everything in this memory, and what they say there is signed with their name.\nFor a memory only theirs, start a Kedalio of their own: docs/claude-ai-connector.md.\n", *person)
	} else {
		fmt.Fprintf(out, "Code: %s (10 minutes, one use). Type it only %s. Give it to nobody, not even an assistant.\n", code.Code, where)
	}
	fmt.Fprintln(out, "Earlier codes no longer work.")
	fmt.Fprintln(out, "Waiting for it to be typed (Ctrl-C stops the waiting, not the code).")
	return waitPair(ctx, auth, code, out)
}

// waitPair says who used the code, or why nobody can any more.
func waitPair(ctx context.Context, auth *identity.Auth, code identity.PairCode, out io.Writer) error {
	tick := time.NewTicker(pairPoll)
	defer tick.Stop()
	for {
		u, err := auth.PairStatus(ctx, code.ID)
		switch {
		case ctx.Err() != nil:
			fmt.Fprintf(out, "\nStopped waiting. The code stays valid until %s.\n", code.Expires.Format("15:04 MST"))
			return nil
		case err != nil:
			return err
		case u.Used && u.ClientID == "":
			fmt.Fprintf(out, "The code was used from %s: that browser is making the passkey.\nIf that was not you, run this command again now, which stops it, then look for a passkey you do not know:\n  %s\n",
				orDash(u.IP), here("passkeys", "list"))
			return nil
		case u.Used:
			fmt.Fprintf(out, "Connected: an app calling itself %q (%s), from %s, access: %s.\nIf that was not you, take the access back:\n  %s\n",
				u.ClientName, u.Kind, orDash(u.IP), u.Scope, here("clients", "revoke", u.ClientID))
			return nil
		case errors.Is(u.Ended, identity.ErrPairExpired):
			fmt.Fprintln(out, "The code expired unused.")
			return nil
		case u.Ended != nil:
			fmt.Fprintf(out, "Nobody can use this code any more: %v.\n", u.Ended)
			return nil
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
}

// here is a command as the owner types it on this installation: the one they just ran came through docker compose in a
// container, where the bare name does not exist outside.
func here(args ...string) string {
	command := strings.Join(append([]string{"kedalio-core"}, args...), " ")
	if update.Contained() {
		return "docker compose exec core " + command
	}
	return command
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
