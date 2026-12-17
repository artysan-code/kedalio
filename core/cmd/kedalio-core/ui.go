package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"kedalio/core/ui"
	"kedalio/core/ui/ai"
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
	// the owner's model key: from the environment (never stored, and gone from this process's environment before the local
	// core is started) or from the system keychain; the key lives in this process, which the system is asked not to dump
	ui.HardenProcess()
	envKey, envProvider, envBase := ai.TakeEnv()
	store := ai.OpenStore(ai.SystemKeychain(), envKey, envProvider, envBase)
	if err := store.EnvProblem(); err != nil {
		return fmt.Errorf("%s, %s or %s is not usable (%v): the key is not taken", ai.EnvKey, ai.EnvProvider, ai.EnvBaseURL, err)
	}
	memory := "server:" + *server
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
		h, err := ui.NewServerHub(*server, bearer, version, func(addr string) error {
			fmt.Fprintf(stderr, "Sign in to the server here (the page must say “Kedalio page %s”):\n  %s\n", hub.Code(), addr)
			return open(addr)
		})
		if err != nil {
			return err
		}
		hub = h
		if *bearerEnv == "" {
			// the sign-in happens in another window: the terminal says when it worked and that this must keep running
			host := h.Host()
			h.OnReady = func() {
				fmt.Fprintf(stderr, "Signed in to %s. Keep this running while you use the page; Ctrl-C to stop.\n", host)
			}
		}
	} else {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		hub = ui.NewLocalHub(exe, *data, version)
		dir := *data
		if dir == "" {
			home, _ := os.UserHomeDir()
			cfg, _ := os.UserConfigDir()
			dir, _ = defaultDataDir(runtime.GOOS, home, cfg, os.Getenv("XDG_DATA_HOME"))
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		memory = "data:" + dir
	}
	srv, err := ui.New(ui.Options{Hub: hub, Listen: *listen, Lang: *lang, AI: store, Memory: memory})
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
