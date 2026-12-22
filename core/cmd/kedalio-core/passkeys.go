package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"kedalio/core/identity"
)

// runPasskeys is `kedalio-core passkeys [-data dir] list | remove [-yes] <id>`: the owner's way to see the passkeys of an
// instance and take one away (the first passkey is made at /setup with an approval code, so one the owner did not mean to
// approve must be findable). Removing one also signs every browser out; removing the last one brings approval codes back
// (ADR 0013), so it asks first, or takes -yes. No key material is printed.
func runPasskeys(ctx context.Context, args []string, in io.Reader, out io.Writer, tty bool) error {
	fs := flag.NewFlagSet("passkeys", flag.ContinueOnError)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	yes := fs.Bool("yes", false, "remove the last passkey without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	// after `remove` only a literal -yes is a flag: an id is base64url and may start with a dash
	if len(rest) > 1 && rest[0] == "remove" {
		ids := []string{"remove"}
		for _, a := range rest[1:] {
			if a == "-yes" || a == "--yes" {
				*yes = true
			} else {
				ids = append(ids, a)
			}
		}
		rest = ids
	}
	if len(rest) == 0 || (rest[0] != "list" && rest[0] != "remove") || (rest[0] == "remove") != (len(rest) == 2) || len(rest) > 2 {
		return errors.New("usage: kedalio-core passkeys [-data dir] list | remove [-yes] <id>")
	}
	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := identity.Migrate(ctx, d); err != nil {
		return err
	}
	keys := identity.NewPasskeys(d, identity.Site{})
	if rest[0] == "remove" {
		if !*yes {
			list, err := keys.List(ctx)
			if err != nil {
				return err
			}
			// an id that does not match it is left to Remove, which refuses it
			if len(list) == 1 && len(rest[1]) >= 4 && strings.HasPrefix(list[0].ID, rest[1]) {
				if !tty {
					return errors.New("this is the last passkey: run it in a terminal to be asked, or add -yes")
				}
				fmt.Fprint(out, "This is the last passkey. Without it, new clients are approved with a code again, which is easier to abuse. Remove it? [y/N] ")
				line, _ := bufio.NewReader(in).ReadString('\n')
				if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
					fmt.Fprintln(out, "\nnot removed")
					return nil
				}
			}
		}
		id, err := keys.Remove(ctx, rest[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "removed the passkey %s and signed every browser out\n", id)
		return nil
	}
	list, err := keys.List(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tCREATED\tLAST USED")
	for _, k := range list {
		used := k.Used
		if used == "" {
			used = "never"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", k.ID, k.Name, k.Created, used)
	}
	return w.Flush()
}
