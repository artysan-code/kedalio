package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"kedalio/core/db"
	"kedalio/core/identity"
	"kedalio/core/instance"
	"kedalio/core/online"
)

// serve is the server behind the way in, on a loopback port, over the same data folder the local clients use (the
// database is shared between processes, docs/local.md). ready, when not nil, is closed once it listens.
func (e *onlineEnv) serve(ctx context.Context, data string, ready chan<- struct{}) error {
	set, err := online.Load(data)
	if err != nil {
		return err
	}
	if !set.Open || set.Address == "" {
		return errors.New("nothing to serve: `kedalio-core online` opens the address first")
	}
	// the connector wants an owner's token; here nobody has one, so it is made and forgotten: the passkey, or a code, is
	// the only way in
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	var bad error
	o := instance.Options{
		Data: data, Version: version, Token: hex.EncodeToString(b[:]), PublicURL: set.Address,
		ClientIPHeader: set.IPHeader, TrustedProxies: loopback,
		Owner: env("OWNER", ""), EmbedURL: env("EMBED_URL", ""), EmbedModel: env("EMBED_MODEL", ""), EmbedAPIKey: os.Getenv("KEDALIO_EMBED_API_KEY"),
		BackupDir: env("BACKUP_DIR", ""), BackupEvery: envDuration("BACKUP_EVERY", 24*time.Hour, &bad), BackupKeep: envInt("BACKUP_KEEP", db.DefaultKeep, &bad),
	}
	if bad != nil {
		return bad
	}
	keepOwnCopies(&o)
	// the port first: a second server must not open the database to find out it is not needed
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(set.Port)))
	if err != nil {
		return fmt.Errorf("port %d of this computer is taken, maybe by a `kedalio-core online -here` in another terminal: %w", set.Port, err)
	}
	ctx, stop := context.WithCancel(ctx)
	inst, err := o.Start(ctx)
	if err != nil {
		stop()
		l.Close()
		if errors.Is(err, instance.ErrLocked) {
			return fmt.Errorf("%s has a database but not its key file (kek): put the key file back", data)
		}
		return err
	}
	defer func() {
		stop() // the background work ends with ctx, and Close waits for it
		inst.Close()
	}()
	visitor := identity.IPSource{Header: o.ClientIPHeader, Trusted: o.TrustedProxies}.ClientIP
	srv := &http.Server{Handler: bounded(online.Handler(inst.Handler, set, visitor)), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(l) }()
	slog.Info("kedalio-core online", "address", set.Address, "port", set.Port, "data", data)
	if ready != nil {
		close(ready)
	}
	// `off`, or a later `online`, from another terminal ends this server too, whoever started it
	look := time.NewTicker(e.poll)
	defer look.Stop()
	for open := true; open; {
		select {
		case err := <-errc:
			return err
		case <-ctx.Done():
			open = false
		case <-look.C:
			now, err := online.Load(data)
			open = err != nil || (now.Open && now.Run == set.Run)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func (e *onlineEnv) pack(ctx context.Context, data, file string) error {
	set, err := online.Load(data)
	if err != nil {
		return err
	}
	if set.Open {
		return errors.New("this memory is open at " + set.Address + ": what is written during the move would stay behind. Close it first with `kedalio-core online off`, and close Claude on this computer too")
	}
	var w io.Writer = os.Stdout
	var f *os.File
	if file != "-" {
		if f, err = os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err != nil {
			return err
		}
		w = f
	} else if st, _ := os.Stdout.Stat(); st != nil && st.Mode()&os.ModeCharDevice != 0 {
		return errors.New("the package holds the key of your memory: send it into a pipe or name a file")
	}
	m, err := online.Pack(ctx, data, version, w)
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

func (e *onlineEnv) unpack(ctx context.Context, data, file string) error {
	var r io.Reader = os.Stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	m, err := online.Unpack(ctx, r, data)
	if err != nil {
		return err
	}
	e.say("The memory is in %s, whole: %d rows in %d tables, each counted on both sides.", data, m.Total(), len(m.Rows))
	if m.Address != "" {
		e.say("Its address is %s. To keep it, and with it your passkey and connected apps, give the old computer another\n"+
			"name in Tailscale and this one the old name, before `kedalio-core online` (docs/online.md).", m.Address)
	}
	return nil
}
