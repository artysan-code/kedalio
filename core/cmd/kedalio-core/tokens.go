package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"

	"kedalio/core/feed"
	"kedalio/core/identity"
	"kedalio/core/mcp"
)

const tokensUsage = "usage: kedalio-core tokens [-data dir] create <name> -policy cloud | create <name> -policy ingest -collection <id> | create <name> -policy calendar [-detail private|titles] [-public-url url] | list | revoke <name>"

// calendarPolicy is the policy of a token that opens a calendar feed and nothing else: /mcp does not know it (tokenPolicies).
const calendarPolicy = "calendar"

// runTokens is `kedalio-core tokens [-data dir] create <name> -policy <policy> | list | revoke <name>`: the operator's
// way to make the static bearer tokens headless agents call /mcp with, each bound to a policy and to its own author
// name, and to take one away. It runs beside a running core (openData). A token's text is printed once, by create; the
// database keeps its hash only, and no log line carries it.
func runTokens(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("tokens", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	if err := fs.Parse(args); err != nil {
		return errors.New(tokensUsage)
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return errors.New(tokensUsage)
	}
	cmd, rest := rest[0], rest[1:]

	// flag stops at the first argument that is not a flag, so create reads its own flags after the name
	var name, policy, detail, publicURL, collection string
	switch cmd {
	case "create":
		cf := flag.NewFlagSet("tokens create", flag.ContinueOnError)
		cf.SetOutput(io.Discard)
		p := cf.String("policy", "", "what the token may do: cloud, or calendar (a feed of due tasks)")
		d := cf.String("detail", "", "calendar only: private (the feed says «Task due») or titles")
		c := cf.String("collection", "", "ingest only: the id of the one collection the token may add text documents to")
		u := cf.String("public-url", env("PUBLIC_URL", ""), "calendar only: the origin the core is reached at, to print the feed URL")
		if len(rest) == 0 {
			return errors.New(tokensUsage)
		}
		name = rest[0]
		if err := cf.Parse(rest[1:]); err != nil || cf.NArg() != 0 {
			return errors.New(tokensUsage)
		}
		switch {
		case *p == mcp.IngestPolicy:
			if *c == "" {
				return errors.New("the ingest policy needs -collection <id>: the one collection it may add documents to")
			}
			if *d != "" {
				return errors.New("-detail is for the calendar policy only")
			}
			collection, detail = *c, *c
		case *c != "":
			return errors.New("-collection is for the ingest policy only")
		case *p == calendarPolicy:
			if *d == "" {
				*d = string(feed.Private)
			}
			if !feed.ValidDetail(feed.Detail(*d)) {
				return fmt.Errorf("unknown detail %q: private or titles", *d)
			}
			detail, publicURL = *d, strings.TrimRight(*u, "/")
		case !mcp.KnownPolicy(*p):
			return fmt.Errorf("unknown policy %q: cloud, ingest or calendar", *p)
		case *d != "":
			return errors.New("-detail is for the calendar policy only")
		}
		policy = *p
	case "revoke":
		if len(rest) != 1 {
			return errors.New(tokensUsage)
		}
		name = rest[0]
	case "list":
		if len(rest) != 0 {
			return errors.New(tokensUsage)
		}
	default:
		return errors.New(tokensUsage)
	}

	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := identity.Migrate(ctx, d); err != nil {
		return err
	}
	tk := identity.NewTokens(d)
	if collection != "" {
		// a token for a collection that does not exist would fail every call, and a typo would pass for a working token
		var n int
		if err := d.QueryRowContext(ctx, "select count(*) from search_collections where id = ?", collection).Scan(&n); err != nil || n == 0 {
			return fmt.Errorf("no collection %q (memory_list what collections shows the ids)", collection)
		}
	}

	switch cmd {
	case "create":
		token, err := tk.CreateWith(ctx, name, policy, detail)
		if err != nil {
			return err
		}
		slog.Info("token created", "name", name, "policy", policy)
		if policy == calendarPolicy {
			// the URL is the secret: printed here, once, and kept nowhere (the database has the token's hash)
			fmt.Fprintf(out, "calendar feed %s (detail %s). The URL will not be shown again; subscribe to it now:\n%s\n",
				name, detail, publicURL+"/calendar/"+token+".ics")
			return nil
		}
		if policy == mcp.IngestPolicy {
			fmt.Fprintf(out, "token %s (policy ingest, collection %s): it may add text documents to that collection and append a line to the inbox, nothing else. It will not be shown again; keep it now:\n%s\n", name, collection, token)
			return nil
		}
		fmt.Fprintf(out, "token %s (policy %s). It will not be shown again; keep it now:\n%s\n", name, policy, token)
	case "revoke":
		if err := tk.Revoke(ctx, name); err != nil {
			return err
		}
		slog.Info("token revoked", "name", name)
		fmt.Fprintf(out, "revoked %s: the next call with it gets 401\n", name)
	default:
		list, err := tk.List(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tPOLICY\tDETAIL\tCREATED\tLAST USED\tREVOKED")
		for _, e := range list {
			used, revoked := e.Used, e.Revoked
			if used == "" {
				used = "never"
			}
			if revoked == "" {
				revoked = "-"
			}
			detail := e.Detail
			if detail == "" {
				detail = "-"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Name, e.Policy, detail, e.Created, used, revoked)
		}
		return w.Flush()
	}
	return nil
}
