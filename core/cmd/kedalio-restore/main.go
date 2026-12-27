// Command kedalio-restore fetches a copy of the core's database from the S3-compatible store the core sends its backups
// to, into a new data folder (see «Backups and restore» in the README).
//
//	BACKUP_S3_ACCESS_KEY=… BACKUP_S3_SECRET_KEY=… kedalio-restore -endpoint https://<account>.r2.cloudflarestorage.com \
//	    -bucket kedalio-backups -to /data/core
//
// The settings are the core's own flags and their KEDALIO_CORE_BACKUP_S3_* twins. The two keys are read from the
// environment because the vault that held them was on the lost server: take them from where you keep them. The
// copy is still encrypted; start kedalio-core on the folder (it comes up locked) and POST the recovery code to /unlock.
// The copy's tag is checked before it is kept: the recovery code comes in KEDALIO_RECOVERY_CODE. -list shows what the store
// has, newest last; -name picks a copy and the newest is the default. A copy older than the newest verified one needs
// -allow-older, a copy with no tag needs -allow-unsigned. -from <folder> reads the copies and tags from a local backup
// folder instead (no store settings or keys, the same checks); it excludes -endpoint, -bucket, -region and -prefix.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"kedalio/core/db"
	"kedalio/core/offsite"
	"kedalio/core/vault"
)

func env(name, def string) string {
	if v := os.Getenv("KEDALIO_CORE_BACKUP_S3_" + name); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kedalio-restore:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("kedalio-restore", flag.ContinueOnError)
	c := &offsite.Client{}
	fs.StringVar(&c.Endpoint, "endpoint", env("ENDPOINT", ""), "the store's address (https://<account>.r2.cloudflarestorage.com)")
	fs.StringVar(&c.Bucket, "bucket", env("BUCKET", ""), "the bucket")
	fs.StringVar(&c.Region, "region", env("REGION", "auto"), "the store's region (auto for Cloudflare R2)")
	fs.StringVar(&c.Prefix, "prefix", env("PREFIX", offsite.DefaultPrefix), "the folder in the bucket the core writes to")
	to := fs.String("to", "", "the data folder to restore into: a new, empty one")
	name := fs.String("name", "", "the copy to fetch (core-<time>.db); the newest when empty")
	allowUnsigned := fs.Bool("allow-unsigned", false, "accept a copy that has no tag (made before copies were signed); it is not checked")
	allowOlder := fs.Bool("allow-older", false, "accept a copy older than the newest one the store holds a valid tag for (a possible rollback)")
	list := fs.Bool("list", false, "list the copies in the store and stop")
	from := fs.String("from", "", "restore from this local folder of encrypted copies (core-*.db and their .tag) instead of the store; needs no store settings or keys")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c.Prefix = db.NormalizeS3Prefix(c.Prefix)

	// only a flag given on the command line conflicts: the KEDALIO_CORE_BACKUP_S3_* settings may sit in the environment
	// of a machine that restores from a folder
	var src offsite.Source = c
	fromGiven, explicit := false, false
	fs.Visit(func(f *flag.Flag) {
		fromGiven = fromGiven || f.Name == "from"
		explicit = explicit || f.Name == "endpoint" || f.Name == "bucket" || f.Name == "region" || f.Name == "prefix"
	})
	// an empty -from is most likely an unset shell variable: falling back to the store would be a surprise
	if fromGiven && *from == "" {
		return errors.New("-from is empty: give the backup folder")
	}
	if fromGiven {
		if explicit {
			return errors.New("-from reads a local folder: it cannot be combined with -endpoint, -bucket, -region or -prefix")
		}
		src = offsite.DirSource{Dir: *from}
	} else {
		access, secret := os.Getenv("BACKUP_S3_ACCESS_KEY"), os.Getenv("BACKUP_S3_SECRET_KEY")
		if c.Endpoint == "" || c.Bucket == "" || access == "" || secret == "" {
			return errors.New("-from, or -endpoint, -bucket and the environment BACKUP_S3_ACCESS_KEY and BACKUP_S3_SECRET_KEY, are needed")
		}
		c.Credentials = func(context.Context) (string, string, error) { return access, secret, nil }
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	if *list {
		objects, err := src.List(ctx)
		if err != nil {
			return err
		}
		for _, o := range objects {
			fmt.Printf("%s\t%d bytes\n", o.Name, o.Size)
		}
		return nil
	}
	if *to == "" {
		return errors.New("-to is the new data folder")
	}
	// the tags are signed under a key derived from the instance key, so the recovery code is needed to check a copy; like
	// the store's keys it comes from the environment, never from an argument
	kek, err := recoveryKey(os.Getenv("KEDALIO_RECOVERY_CODE"))
	if err != nil {
		return err
	}
	key, err := vault.DatabaseKey(kek)
	if err != nil {
		return err
	}
	got, err := offsite.Restore(ctx, src, *name, *to, offsite.RestoreOptions{
		Key: key, AllowUnsigned: *allowUnsigned, AllowOlder: *allowOlder,
		Warn: func(msg string) { fmt.Fprintln(os.Stderr, "kedalio-restore: warning:", msg) },
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s is in %s/core.db, still encrypted. Start kedalio-core -data %s: it comes up locked; "+
		"POST {\"code\": \"<the recovery code>\"} to /unlock.\n", got, *to, *to)
	return nil
}

// recoveryKey tells a missing recovery code from a malformed one, so a mistyped code is not reported as absent.
func recoveryKey(code string) ([]byte, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("the environment KEDALIO_RECOVERY_CODE (the recovery code) is needed to check the copy's tag")
	}
	kek, ok := vault.KeyFromCode(code)
	if !ok {
		return nil, errors.New("KEDALIO_RECOVERY_CODE is not a valid recovery code: check it against the one saved at setup")
	}
	return kek, nil
}
