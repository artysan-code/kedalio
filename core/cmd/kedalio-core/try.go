package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"time"

	"kedalio/core/instance"
	"kedalio/core/mirror"
	"kedalio/examples"
)

const tryUsage = "usage: kedalio-core try [-data folder]"

// tryExample is the example `try` opens.
const tryExample = "freelance"

var isoDate = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}`)

// shiftDates moves every ISO date in a text by some days. The length of the text does not change.
func shiftDates(text string, days int) string {
	return isoDate.ReplaceAllStringFunc(text, func(s string) string {
		t, err := time.Parse(time.DateOnly, s)
		if err != nil {
			return s
		}
		return t.AddDate(0, 0, days).Format(time.DateOnly)
	})
}

// mondayOf is the Monday of a day's week, at midnight UTC.
func mondayOf(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// datedExample writes an example in dir as an export folder whose dates count from this week. The move is by whole
// weeks, so the weekdays stay right.
func datedExample(name, dir string, now time.Time) (mirror.Manifest, error) {
	var m mirror.Manifest
	raw, err := examples.FS.ReadFile(path.Join(name, mirror.ManifestName))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	days := int(mondayOf(now).Sub(mondayOf(m.Created)).Hours() / 24)
	m.Created = mondayOf(now)
	for i, f := range m.Files {
		b, err := examples.FS.ReadFile(path.Join(name, f.Path))
		if err != nil {
			return m, err
		}
		b = []byte(shiftDates(string(b), days))
		file := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return m, err
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return m, err
		}
		m.Files[i] = mirror.HashBytes(f.Path, b)
		m.Files[i].Created, m.Files[i].Updated, m.Files[i].By = shiftDates(f.Created, days), shiftDates(f.Updated, days), f.By
	}
	return m, mirror.WriteManifest(dir, m)
}

// runTry is `kedalio-core try`: a memory that somebody else has already lived in, in a folder of its own and dated from
// this week, so that the first question gets an answer before a person has told it anything. It never opens a folder
// that holds something: the person's own memory is not an example.
func runTry(ctx context.Context, args []string, out io.Writer, now time.Time) error {
	fs := flag.NewFlagSet("try", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	data := fs.String("data", filepath.Join(home, "kedalio-example"), "a new or empty folder for the example")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w; %s", err, tryUsage)
	}
	if fs.NArg() > 0 {
		return errors.New(tryUsage)
	}
	dir, err := filepath.Abs(*data)
	if err != nil {
		return err
	}
	if there, err := os.ReadDir(dir); err == nil && len(there) > 0 {
		return fmt.Errorf("%s is not empty: the example goes into a folder of its own; delete that one if it is an old example, or name another with -data", dir)
	}
	tmp, err := os.MkdirTemp("", "kedalio-example-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	m, err := datedExample(tryExample, tmp, now)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// the first start makes the key the import needs
	run, stop := context.WithCancel(ctx)
	inst, err := instance.Options{Data: dir, Language: m.Language, Version: version, Stdio: true}.Start(run)
	stop()
	if err != nil {
		return err
	}
	if err := inst.Close(); err != nil {
		return err
	}
	if err := runImport(ctx, []string{"-data", dir, tmp}, io.Discard); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	conf, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{
		"kedalio": map[string]any{"command": self, "args": []string{"stdio", "-data", dir}},
	}}, "", "  ")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(file, append(conf, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, `The example is in %s: Alice, a freelance illustrator, and her four clients. Nobody in it is real.

Open it in Claude Code, for one conversation:
  claude --strict-mcp-config --mcp-config "%s"
For another app, copy the server of that file into its settings (docs/clients.md).

Then ask: What do I have to send in the next two weeks, and to whom?
Nine more things to say: https://github.com/artysan-code/kedalio/blob/release/docs/examples.md
When you have seen enough, delete the folder.
`, dir, file)
	return nil
}
