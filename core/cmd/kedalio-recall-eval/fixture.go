package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/core/vault"
)

// buildFixture makes a data folder the way the core does, in dir, with one page per .md file under pages (the file's
// path under pages is the page's path), and closes it. It is the made-up memory of core/recalleval/testdata: no model,
// no clock, the same pages every time.
func buildFixture(ctx context.Context, pages, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	raw, err := vault.HostKey(dir, true)
	if err != nil {
		return "", err
	}
	key, err := vault.DatabaseKey(raw)
	if err != nil {
		return "", err
	}
	d, err := db.OpenEncrypted(filepath.Join(dir, "core.db"), key)
	if err != nil {
		return "", err
	}
	defer d.Close()
	if err := vault.Migrate(ctx, d); err != nil {
		return "", err
	}
	if _, err := vault.Open(ctx, d, dir); err != nil {
		return "", err
	}
	if err := memory.Migrate(ctx, d); err != nil {
		return "", err
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		return "", err
	}
	if err := tasks.Migrate(ctx, d); err != nil {
		return "", err
	}
	if err := projects.Migrate(ctx, d); err != nil {
		return "", err
	}
	store := memory.New(d, ix)
	store.Areas = memory.AreasEN
	n := 0
	err = filepath.WalkDir(pages, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(pages, p)
		if err != nil {
			return err
		}
		if _, err := store.Write(ctx, filepath.ToSlash(rel), string(body), "owner"); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		n++
		return nil
	})
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", fmt.Errorf("%s holds no .md page", pages)
	}
	return dir, nil
}
