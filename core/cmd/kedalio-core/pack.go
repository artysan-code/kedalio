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

	"kedalio/core/carry"
)

// runCarry is `kedalio-core pack [-data dir] FILE` and `kedalio-core unpack [-data dir] FILE`: it carries the whole
// memory to another computer. FILE - is stdout for pack and stdin for unpack.
func runCarry(ctx context.Context, cmd string, args []string, out io.Writer) error {
	usage := "usage: kedalio-core " + cmd + " [-data dir] FILE   (- is a pipe)"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() { fmt.Fprintln(out, usage); fs.PrintDefaults() }
	data := fs.String("data", env("DATA", ""), "folder of the database; empty: the one Claude uses on this computer")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(usage)
	}
	if *data == "" {
		home, _ := os.UserHomeDir()
		cfg, _ := os.UserConfigDir()
		var err error
		if *data, err = defaultDataDir(runtime.GOOS, home, cfg, os.Getenv("XDG_DATA_HOME")); err != nil {
			return err
		}
	}
	abs, err := filepath.Abs(*data)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP) // SIGHUP: the terminal was closed
	defer stop()
	if cmd == "pack" {
		return pack(ctx, abs, fs.Arg(0))
	}
	return unpack(ctx, abs, fs.Arg(0), out)
}

func pack(ctx context.Context, data, file string) error {
	var err error
	var w io.Writer = os.Stdout
	var f *os.File
	if file != "-" {
		if f, err = os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err != nil {
			return err
		}
		w = f
	} else if st, _ := os.Stdout.Stat(); st != nil && st.Mode()&os.ModeCharDevice != 0 {
		return errors.New("the package holds the key of your memory: send it into a pipe or name a file")
	} else {
		// a reader that goes away would kill the process by signal, and leave the copy of the database behind
		signal.Ignore(syscall.SIGPIPE)
	}
	m, err := carry.Pack(ctx, data, version, w)
	if f != nil {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(file)
		}
	}
	if err != nil {
		return err
	}
	// stderr: stdout may be the package itself
	fmt.Fprintf(os.Stderr, "Packed the whole memory as it is now: %d rows in %d tables.\n", m.Total(), len(m.Rows))
	if code := filepath.Join(data, "first-run.txt"); exists(code) {
		fmt.Fprintf(os.Stderr, "The recovery code does not travel, and it is shown only once: copy it from %s somewhere safe, and keep this folder until you have used the new one.\n", code)
	}
	if f != nil {
		fmt.Fprintf(os.Stderr, "Whoever has %s can read all of it: delete it once it is unpacked.\n", file)
	}
	return nil
}

func unpack(ctx context.Context, data, file string, out io.Writer) error {
	var r io.Reader = os.Stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	m, err := carry.Unpack(ctx, r, data)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The memory is in %s, whole: %d rows in %d tables, each counted on both sides.\n", data, m.Total(), len(m.Rows))
	return nil
}
