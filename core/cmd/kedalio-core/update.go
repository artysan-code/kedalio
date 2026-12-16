package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"kedalio/core/update"
)

// updateEnv is what `kedalio-core update` runs against; main fills it with the real ones, a test with its own.
type updateEnv struct {
	src          update.Source
	exe          func() (string, error)
	goos, goarch string
	tty          bool
	in           io.Reader
	out, errw    io.Writer
}

func realUpdateEnv() updateEnv {
	st, _ := os.Stdin.Stat()
	return updateEnv{
		src: update.Source{}, exe: os.Executable, goos: runtime.GOOS, goarch: runtime.GOARCH,
		tty: st != nil && st.Mode()&os.ModeCharDevice != 0,
		in:  os.Stdin, out: os.Stdout, errw: os.Stderr,
	}
}

// byHand is what to run when this program will not replace itself.
func byHand(goos string) string {
	if goos == "windows" {
		return "  irm https://github.com/artysan-code/kedalio/releases/latest/download/get.ps1 | iex"
	}
	return "  curl -fsSL https://kedalio.com/get.sh | sh"
}

// resolveExe is the real file of the running program: a symlink (~/.local/bin/kedalio-core -> somewhere) is followed,
// because the files that are replaced are the real ones, and kedalio-restore is looked for beside them.
func resolveExe(e updateEnv) (string, error) {
	exe, err := e.exe()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	return exe, err
}

// runUpdate is `kedalio-core update [-check] [-yes]`: it replaces kedalio-core and kedalio-restore with the latest
// release, after asking, and then updates the Claude Code plugin if there is one. It never opens the database, never
// downgrades and never installs anything the user did not ask for.
func runUpdate(ctx context.Context, args []string, e updateEnv) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(e.errw)
	check := fs.Bool("check", false, "only say the version this is and the latest release; change nothing")
	yes := fs.Bool("yes", false, "do not ask before replacing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("update takes no arguments")
	}
	out := e.out

	latest, err := e.src.Latest(ctx)
	if err != nil {
		return fmt.Errorf("cannot learn the latest release: %w", err)
	}
	fmt.Fprintf(out, "this is   %s\nlatest is %s\n", version, latest)
	exe, exeErr := resolveExe(e)
	// an update that was cut off (a power cut between the two replacements) or a program that is missing is mended by
	// running update again, even when kedalio-core is already the latest release; only where update may replace them
	repair := exeErr == nil && update.Locate(exe, e.goos) == update.Replaceable && update.Unfinished(filepath.Dir(exe), e.goos)
	switch update.Judge(version, latest) {
	case update.Current:
		if !repair {
			fmt.Fprintln(out, "Already up to date.")
			return nil
		}
		fmt.Fprintln(out, "kedalio-core is the latest release, but this folder holds an unfinished update or lacks kedalio-restore.")
		if *check {
			fmt.Fprintln(out, "To repair it: run `kedalio-core update`.")
			return nil
		}
	case update.Ahead:
		fmt.Fprintln(out, "This build is newer than the latest release; nothing to do (an update never goes back).")
		return nil
	case update.DevBuild:
		fmt.Fprintln(out, "This is a development build, not a release, so it is not compared or replaced. Install a release with:")
		fmt.Fprintln(out, byHand(e.goos))
		return nil
	}
	fmt.Fprintf(out, "%s -> %s   notes: %s\n", version, latest, update.ReleaseNotes(latest))
	if *check {
		fmt.Fprintln(out, "An update is available: run `kedalio-core update`.")
		return nil
	}

	if exeErr != nil {
		return fmt.Errorf("cannot find this program on disk: %w", exeErr)
	}
	if want := update.Names(e.goos)[0]; filepath.Base(exe) != want {
		return fmt.Errorf("this program is %s, not %s: nothing was changed. To install the release:\n%s", filepath.Base(exe), want, byHand(e.goos))
	}
	switch update.Locate(exe, e.goos) {
	case update.InContainer:
		return errors.New("this runs in a container, where the image is what changes; nothing was changed. On the host:\n  docker compose pull\n  docker compose up -d")
	case update.FromPackage:
		return fmt.Errorf("%s belongs to a package manager; nothing was changed. Update it with that tool (apt, brew, nix...), or install the release in a folder you own:\n%s", exe, byHand(e.goos))
	case update.ReadOnly:
		return fmt.Errorf("%s is not writable by you; nothing was changed. Run this as the user who owns it, or install the release in a folder you own:\n%s", filepath.Dir(exe), byHand(e.goos))
	}

	if !*yes {
		if !e.tty {
			return errors.New("no terminal to ask on; nothing was changed. Run `kedalio-core update -yes` to replace without asking")
		}
		fmt.Fprintf(out, "Replace kedalio-core and kedalio-restore in %s? [y/N] ", filepath.Dir(exe))
		line, _ := bufio.NewReader(e.in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(out, "Nothing was changed.")
			return nil
		}
	}

	dir := filepath.Dir(exe)
	if err := e.src.Install(ctx, latest, dir, e.goos, e.goarch); err != nil {
		if errors.Is(err, update.ErrBusy) {
			return err
		}
		return fmt.Errorf("%w (the old version is still in place)", err)
	}
	fmt.Fprintf(out, "Updated kedalio-core and kedalio-restore in %s to %s.\n", dir, latest)

	results, found, listErr := update.UpdatePlugins(ctx)
	var failed bool
	switch {
	case listErr != nil:
		// not the same as "no plugin installed": nobody knows, so say how to check, and fail like a plugin that failed
		failed = true
		fmt.Fprintf(e.errw, "Could not check which Claude Code plugins are installed (%v), so none was touched. The program itself is updated. If you use the plugin, run by hand:\n%s\n", listErr, update.ManualPluginCommands())
	case !found:
		fmt.Fprintln(out, "Claude Code (claude) is not on PATH, so no plugin was touched. If you use the plugin, update it with:")
		fmt.Fprintln(out, update.ManualPluginCommands())
	case len(results) == 0:
		fmt.Fprintln(out, "No Kedalio plugin is installed in Claude Code; none was touched.")
	}
	for _, r := range results {
		if r.Err != nil {
			failed = true
			fmt.Fprintf(e.errw, "The plugin %s was NOT updated (%v): %s\nThe program itself is updated. Run by hand: %s\n", r.Name, r.Err, r.Output, r.Command)
			continue
		}
		fmt.Fprintf(out, "Plugin %s updated.\n", r.Name)
	}
	fmt.Fprintln(out, "Restart Claude Code, Claude Desktop and any other client that uses Kedalio: a process that is already running keeps the old code.")
	if failed {
		return errors.New("the programs are updated, the plugin is not (or could not be checked)")
	}
	return nil
}

// updateTimeout bounds the whole command, so a hung network ends it.
const updateTimeout = 15 * time.Minute
