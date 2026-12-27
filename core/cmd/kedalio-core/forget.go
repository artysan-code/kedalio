package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"kedalio/core/db"
	"kedalio/core/instance"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
)

const forgetUsage = "usage: kedalio-core forget [-data dir] [-any-case] [-yes], the text on standard input"

// forgetUnclean is the key in memory_meta that says a removal was made and the file not yet cleaned of it, so that the
// next run cleans it even though no row holds the text any more.
const forgetUnclean = "forget_unclean"

// isTerminal says whether a person is at the other end of f.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// forgetPattern matches the text as it is, and as JSON writes it where a column holds JSON.
func forgetPattern(text string, anyCase bool) (*regexp.Regexp, error) {
	if utf8.RuneCountInString(strings.TrimSpace(text)) < 4 {
		return nil, errors.New("the text is empty or shorter than 4 characters: it would match all over the memory")
	}
	forms := []string{text}
	for _, html := range []bool{true, false} {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(html)
		if err := e.Encode(text); err != nil {
			return nil, errors.New("the text cannot be read as text")
		}
		forms = append(forms, strings.TrimSuffix(strings.TrimPrefix(b.String(), `"`), "\"\n"))
	}
	// the longest first: of two forms at one place the whole one is taken
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	forms = slices.Compact(forms)
	for i, f := range forms {
		forms[i] = regexp.QuoteMeta(f)
	}
	expr := strings.Join(forms, "|")
	if anyCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		// the compile error quotes the expression, which is the text
		return nil, errors.New("the text cannot be searched for: is it valid UTF-8?")
	}
	if re.MatchString(memory.Removal) {
		return nil, errors.New("the text is part of the mark " + memory.Removal + " that takes its place")
	}
	return re, nil
}

// runForget is `kedalio-core forget`: it removes a text for good from the pages, all their old versions and every other
// place that keeps text. The text comes from standard input, never from an argument, which would stay in the shell
// history and show in the process list; nothing here prints it.
func runForget(ctx context.Context, args []string, in io.Reader, out io.Writer, tty bool) error {
	fs := flag.NewFlagSet("forget", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	anyCase := fs.Bool("any-case", false, "match letters whatever their case")
	yes := fs.Bool("yes", false, "remove without asking")
	// neither error is passed on: the flag's would quote what was typed
	if err := fs.Parse(args); err != nil {
		return errors.New(forgetUsage)
	}
	if fs.NArg() > 0 {
		return errors.New("the text is never an argument, it would stay in the shell history and in the process list; " + forgetUsage)
	}
	r := bufio.NewReader(in)
	var text string
	var err error
	if tty {
		fmt.Fprint(out, "text to forget (one line): ")
		if text, err = r.ReadString('\n'); errors.Is(err, io.EOF) {
			err = nil
		}
	} else {
		var b []byte
		b, err = io.ReadAll(r)
		text = string(b)
	}
	if err != nil {
		return fmt.Errorf("reading the text: %w", err)
	}
	text = strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	re, err := forgetPattern(text, *anyCase)
	if err != nil {
		return err
	}

	if os.Getenv("SQLITE_TMPDIR") == "" {
		// where vacuum puts its copy: the data folder has the room and is the owner's, a container may have no /tmp
		os.Setenv("SQLITE_TMPDIR", *data)
	}
	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	var confirm func() bool
	if tty {
		confirm = func() bool {
			fmt.Fprint(out, "type yes to remove it for good: ")
			answer, _ := r.ReadString('\n')
			return strings.TrimSpace(answer) == "yes"
		}
	}
	removed, err := forgetIn(ctx, d, re, *yes, confirm, out)
	if removed {
		forgetOutside(*data, out)
	}
	if err != nil {
		// an error of the database may quote a value
		return errors.New(re.ReplaceAllLiteralString(err.Error(), memory.Removal))
	}
	return nil
}

// forgetIn counts, asks, removes and cleans the file, and says whether it did. confirm is nil when there is nobody to
// ask.
func forgetIn(ctx context.Context, d *sql.DB, re *regexp.Regexp, yes bool, confirm func() bool, out io.Writer) (bool, error) {
	// one connection, so that secure_delete holds for every write (as in runRevisions)
	d.SetMaxOpenConns(1)
	if _, err := d.ExecContext(ctx, "pragma secure_delete = on"); err != nil {
		return false, err
	}
	if err := memory.Migrate(ctx, d); err != nil {
		return false, err
	}
	index, err := search.New(ctx, d)
	if err != nil {
		return false, err
	}
	if err := tasks.Migrate(ctx, d); err != nil {
		return false, err
	}
	store := memory.New(d, index)
	store.SetTaskIndexer(tasks.Index{Me: "owner"})

	before, err := store.Forget(ctx, re, true)
	if err != nil {
		return false, err
	}
	var unclean int
	if err := d.QueryRowContext(ctx, "select count(*) from memory_meta where k = ?", forgetUnclean).Scan(&unclean); err != nil {
		return false, err
	}
	forgetTable(before, out)
	if len(before.Found) == 0 {
		if unclean == 0 {
			return false, nil
		}
		fmt.Fprintln(out, "an earlier removal left the file to clean")
	}
	if !yes {
		if confirm == nil {
			fmt.Fprintln(out, "nothing was changed: run it again with -yes to remove it")
			return false, nil
		}
		if !confirm() {
			fmt.Fprintln(out, "nothing was changed")
			return false, nil
		}
	}
	// before the removal, so that a run stopped anywhere after it is finished by the next
	if _, err := d.ExecContext(ctx, "insert or ignore into memory_meta (k, v) values (?, '1')", forgetUnclean); err != nil {
		return false, err
	}
	if len(before.Found) > 0 {
		done, err := store.Forget(ctx, re, false)
		if err != nil {
			if unclean == 0 {
				_, derr := d.ExecContext(ctx, "delete from memory_meta where k = ?", forgetUnclean)
				err = errors.Join(err, derr)
			}
			return false, err
		}
		n := 0
		for _, c := range done.Found {
			n += c.Times
		}
		fmt.Fprintf(out, "removed: %d occurrences are now %s\n", n, memory.Removal)
	}
	if err := forgetScrub(ctx, d); err != nil {
		return true, fmt.Errorf("the memory no longer says it, but the file may still hold the old bytes (%w): stop the core if it runs, and run this again with the same text", err)
	}
	fmt.Fprintln(out, "the database file was rewritten without it")
	_, err = d.ExecContext(ctx, "delete from memory_meta where k = ?", forgetUnclean)
	return true, err
}

// forgetScrub takes the freed bytes out of the file: the full-text segments keep the words of removed rows until they
// are rebuilt, the WAL the old pages until it is truncated, and free pages whatever was deleted before this run.
func forgetScrub(ctx context.Context, d *sql.DB) error {
	if _, err := d.ExecContext(ctx, "insert into search_chunks_fts (search_chunks_fts) values ('rebuild')"); err != nil {
		return err
	}
	if err := vacuum(ctx, d); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	// vacuum may number the rows of `revisions` anew, and a running core reads what is new by those numbers
	// (tasks/shelf.go): the epoch makes it read everything again. A transaction of its own, as vacuum takes none.
	if _, err := d.ExecContext(ctx, "update asof_epoch set n = n + 1 where id = 1"); err != nil {
		return err
	}
	var busy, logged, moved int
	if err := d.QueryRowContext(ctx, "pragma wal_checkpoint(truncate)").Scan(&busy, &logged, &moved); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("the checkpoint of the write-ahead log is held by another process")
	}
	return nil
}

// vacuum rewrites the database file. SQLite writes all of it to a temporary file first, which the core's connections
// keep in memory: a database of a few hundred MB does not fit there. On disk that file is enciphered like the database,
// with a key nobody keeps.
func vacuum(ctx context.Context, d *sql.DB) error {
	c, err := d.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, "pragma temp_store = file"); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "vacuum")
	_, back := c.ExecContext(ctx, "pragma temp_store = memory")
	return errors.Join(err, back)
}

// forgetTable tells where the text is, in numbers.
func forgetTable(f memory.Forgotten, out io.Writer) {
	line := func(place string, c memory.Count) {
		fmt.Fprintf(out, "  %-34s %7d %7d\n", place, c.Places, c.Times)
	}
	if len(f.Found) == 0 {
		fmt.Fprintln(out, "found nowhere that can be rewritten")
	} else {
		fmt.Fprintf(out, "%-36s %7s %7s\n", "found, to be removed:", "places", "times")
		for _, p := range memory.ForgetPlaces {
			if c, ok := f.Found[p]; ok {
				line(p, c)
			}
		}
		for _, p := range slices.Sorted(maps.Keys(f.Found)) {
			if !slices.Contains(memory.ForgetPlaces, p) {
				line(p, f.Found[p])
			}
		}
	}
	if len(f.Kept) > 0 {
		fmt.Fprintln(out, "held also here, and left as it is (settings, keys, names a sign-in goes by):")
		for _, p := range slices.Sorted(maps.Keys(f.Kept)) {
			line(p, f.Kept[p])
		}
	}
	if f.Paths > 0 {
		fmt.Fprintf(out, "page paths that hold it: %d. A path cannot be rewritten: rename or delete those pages before, or the links to them that hold the text are lost (old paths stay in their history)\n", f.Paths)
	}
	if f.Files > 0 {
		fmt.Fprintf(out, "documents with a file that is not text and may hold it: %d. The file cannot be rewritten: delete those documents\n", f.Files)
	}
}

// forgetOutside tells what the removal cannot reach. It deletes nothing.
func forgetOutside(data string, out io.Writer) {
	fmt.Fprintln(out, "out of reach:")
	dirs := []string{backupDir(env("BACKUP_DIR", "")), filepath.Join(data, instance.OwnBackupsDir), filepath.Join(data, db.FallbackCopyDirName)}
	seen := map[string]bool{"": true}
	total := 0
	for _, dir := range dirs {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		copies, err := db.Copies(dir)
		if err != nil {
			fmt.Fprintf(out, "  copies in %s could not be listed: %v\n", dir, err)
		} else if len(copies) > 0 {
			fmt.Fprintf(out, "  %d copies in %s made before now may hold the text\n", len(copies), dir)
			total += len(copies)
		}
	}
	if total == 0 {
		fmt.Fprintln(out, "  no copy found in the data folder")
	}
	if files, _ := filepath.Glob(filepath.Join(data, "asof", "*.db")); len(files) > 0 {
		fmt.Fprintf(out, "  %d temporary snapshots of past days in %s, deleted by the running core within the hour\n", len(files), filepath.Join(data, "asof"))
	}
	fmt.Fprintln(out, "  a running core writes its activity log once a minute: run this again in a minute to catch a late question")
	fmt.Fprintln(out, "  make a new copy, then delete the old ones by hand; the same for copies in a -backup-dir only the core is told of, copies on an S3 store and exported folders")
}
