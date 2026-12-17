package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"kedalio/core/ui"
)

// runUI is `kedalio-core ui`: a page on this computer that reads the memory, in the owner's browser, from the local
// data or from a server (docs/ui.md, ADR 0010). It writes no page.
func runUI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", env("DATA", ""), "local data folder; empty: the platform's application data folder (as `stdio`)")
	server := fs.String("server", "", "read a server's memory instead: https://host (a trial server may be http on a loopback address)")
	bearerEnv := fs.String("bearer-env", "", "with -server: the name of an environment variable that holds a bearer token, instead of signing in")
	listen := fs.String("listen", "", "a loopback address to listen on; empty: 127.0.0.1 with a free port")
	lang := fs.String("lang", "", "the page's language, it or en; empty: the memory's own (English until a core says another)")
	noOpen := fs.Bool("no-open", false, "do not start the browser: print what to open")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *server == "" && *bearerEnv != "" {
		return errors.New("-bearer-env goes with -server")
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	open := ui.OpenBrowser
	if *noOpen {
		open = func(string) error { return errors.New("-no-open") }
	}
	var hub *ui.Hub
	if *server != "" {
		var bearer string
		if *bearerEnv != "" {
			if bearer = os.Getenv(*bearerEnv); bearer == "" {
				return fmt.Errorf("%s is empty", *bearerEnv)
			}
			// the browser the page starts must not inherit it
			os.Unsetenv(*bearerEnv)
		}
		ui.HardenProcess()
		h, err := ui.NewServerHub(*server, bearer, version, func(addr string) error {
			fmt.Fprint(stderr, signInNotice(hub.Code(), addr))
			return open(addr)
		})
		if err != nil {
			return err
		}
		hub = h
	} else {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		hub = ui.NewLocalHub(exe, *data, version)
	}
	srv, err := ui.New(ui.Options{Hub: hub, Listen: *listen, Lang: *lang})
	if err != nil {
		return err
	}
	defer hub.Close()
	hub.Start(ctx)

	launch, err := srv.LaunchFile("")
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Kedalio page on http://%s (this computer only). Stop it with Ctrl-C.\n", srv.Addr())
	if *server != "" && *bearerEnv == "" {
		fmt.Fprintf(stdout, "Sign-in code of this start: %s\n", hub.Code())
	}
	if *noOpen {
		fmt.Fprintf(stdout, "Open this file in your browser to enter (it works once, for two minutes):\n  %s\n", launch)
	} else if err := open(launch); err != nil {
		fmt.Fprintf(stdout, "Could not start the browser (%v). Open this file in it (it works once, for two minutes):\n  %s\n", err, launch)
	}
	return srv.Serve(ctx)
}

// signInNotice is what the terminal says when the server's sign-in page is to be opened: the address on a line of its
// own, exactly as the browser gets it (the terminal is not HTML: no escaping, so a copy of it works).
func signInNotice(code, addr string) string {
	return fmt.Sprintf("Sign in to the server here (the page must say “Kedalio page %s”):\n  %s\n", code, addr)
}
