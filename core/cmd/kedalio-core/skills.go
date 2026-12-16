package main

import (
	"bytes"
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
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
)

const skillsUsage = "usage: kedalio-core skills export [-data dir] [-out folder] [-yes] [page ...]"

// runSkills is `kedalio-core skills export`: the pages of the skills area as Agent Skill folders (a SKILL.md each). It
// first lists the people, clients and projects the pages cite, and writes nothing until it is run again with -yes: the
// owner decides what leaves the memory, and a skill that cites a client may be one to keep at home. It reads the memory,
// changes nothing in it, does not start the core, and may run while the core runs.
func runSkills(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "export" {
		return errors.New(skillsUsage)
	}
	fs := flag.NewFlagSet("skills export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	dir := fs.String("out", "", "folder to put the skill folders in (made when missing; a skill already there is not overwritten)")
	yes := fs.Bool("yes", false, "the owner has seen the names the skills cite: write the folders")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w; %s", err, skillsUsage)
	}
	d, store, _, err := openMemory(ctx, *data)
	if err != nil {
		return err
	}
	defer d.Close()
	list, err := store.List(ctx, store.Areas.Skills+"/", memory.ListOpts{Limit: 100000})
	if err != nil {
		return err
	}
	picked, err := pickSkills(list, fs.Args())
	if err != nil {
		return err
	}
	live, err := store.LivePages(ctx)
	if err != nil {
		return err
	}
	var entities []memory.Info
	for _, p := range live {
		if p.Kind == memory.KindEntity && !strings.HasPrefix(p.Path, store.Areas.Skills+"/") {
			entities = append(entities, p)
		}
	}
	var skills []skillFolder
	for _, p := range picked {
		doc, err := store.Get(ctx, p.Path)
		if err != nil {
			return err
		}
		if doc == nil {
			continue
		}
		f, err := buildSkill(doc.Path, doc.Body)
		if err != nil {
			return err
		}
		f.Cites = citedNames(doc.Body, entities)
		skills = append(skills, f)
	}
	if err := uniqueNames(skills); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d skills:\n", len(skills))
	for _, f := range skills {
		fmt.Fprintf(out, "  %s (%s)\n", f.Name, f.Path)
		for _, c := range f.Cites {
			fmt.Fprintf(out, "    cites %s\n", c)
		}
	}
	fmt.Fprintln(out, "The names are found by comparing words with the pages and projects of the memory, so a person who has no page is not listed: read the skills too.")
	if !*yes || *dir == "" {
		fmt.Fprintln(out, "Nothing written. Once the owner has seen these names, run the same command again with -yes -out <folder>.")
		return nil
	}
	for _, f := range skills {
		if _, err := os.Lstat(filepath.Join(*dir, f.Name)); err == nil {
			return fmt.Errorf("%s already exists in %s: nothing was written; move it away or pick another folder", f.Name, *dir)
		}
	}
	for _, f := range skills {
		if err := os.MkdirAll(filepath.Join(*dir, f.Name), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*dir, f.Name, "SKILL.md"), []byte(f.Text), 0o600); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "wrote %d skills to %s\n", len(skills), *dir)
	return nil
}

// pickSkills is the pages named by the arguments (a path, with or without .md, or a file name), all of them with none.
func pickSkills(list []memory.Info, names []string) ([]memory.Info, error) {
	if len(names) == 0 {
		if len(list) == 0 {
			return nil, errors.New("there are no skills in this memory yet")
		}
		return list, nil
	}
	var out []memory.Info
	for _, n := range names {
		n = strings.TrimSuffix(n, ".md")
		var hit *memory.Info
		for i, p := range list {
			if base := strings.TrimSuffix(p.Path, ".md"); base == n || path.Base(base) == n {
				hit = &list[i]
				break
			}
		}
		if hit == nil {
			return nil, fmt.Errorf("no skill named %q", n)
		}
		if !slices.ContainsFunc(out, func(o memory.Info) bool { return o.Path == hit.Path }) {
			out = append(out, *hit)
		}
	}
	return out, nil
}

// skillFolder is one skill ready to write: its folder name, its SKILL.md and the names it cites.
type skillFolder struct {
	Path  string // the page it comes from
	Name  string // the folder, and the skill's `name`
	Text  string // SKILL.md
	Cites []string
}

func uniqueNames(skills []skillFolder) error {
	seen := map[string]string{}
	for _, f := range skills {
		if other, ok := seen[f.Name]; ok {
			return fmt.Errorf("%s and %s would both be the skill %q: rename one of the pages", other, f.Path, f.Name)
		}
		seen[f.Name] = f.Path
	}
	return nil
}

// citedNames is the entity pages whose name (title, another name or file name) the text holds, as «Title (is, path)»,
// sorted. Words are compared, nothing more.
func citedNames(body string, entities []memory.Info) []string {
	var out []string
	mentions := memory.MentionsIn(body)
	for _, e := range entities {
		for _, n := range append([]string{e.Title, entityFolderName(e.Path)}, e.Aka...) {
			if mentions(n) {
				out = append(out, fmt.Sprintf("%s (%s)", e.Title, e.Path))
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// entityFolderName is the name a page goes by in its folder: a card is named for its folder.
func entityFolderName(p string) string {
	dir, file := path.Split(strings.TrimSuffix(p, ".md"))
	if file == "card" && dir != "" {
		return path.Base(dir)
	}
	return file
}

const (
	skillMaxName = 64
	skillMaxDesc = 1024
)

var (
	skillNameBad   = regexp.MustCompile(`[^a-z0-9]+`)
	skillLink      = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]*))?\]\]`)
	skillAngle     = strings.NewReplacer("<", "", ">", "")
	skillReserved  = []string{"claude", "anthropic"}
	skillMetaKeys  = []string{memory.KeyOrigin, memory.KeyChecked, memory.KeyUntil}
	skillTitleLine = regexp.MustCompile(`^# \S`)
)

// skillName is a file name as a skill name: lower case letters, digits and single hyphens, at most 64.
func skillName(p string) (string, error) {
	n := skillNameBad.ReplaceAllString(memory.Fold(path.Base(strings.TrimSuffix(p, ".md"))), "-")
	n = strings.Trim(n, "-")
	if len(n) > skillMaxName {
		n = strings.Trim(n[:skillMaxName], "-")
	}
	if n == "" {
		return "", fmt.Errorf("%s: its file name has no letter or digit to name a skill by", p)
	}
	for _, r := range skillReserved {
		if strings.Contains(n, r) {
			return "", fmt.Errorf("%s: a skill's name may not contain %q; rename the page", p, r)
		}
	}
	return n, nil
}

// plainText is a text with its [[links]] as the words a reader sees: outside the memory they lead nowhere.
func plainText(s string) string {
	return skillLink.ReplaceAllStringFunc(s, func(m string) string {
		g := skillLink.FindStringSubmatch(m)
		if g[2] != "" {
			return g[2]
		}
		return strings.ReplaceAll(entityFolderName(strings.TrimSpace(g[1])), "-", " ")
	})
}

// oneLine is plainText for a value in the front matter: no angle brackets either, a skill's description may hold no tags.
func oneLine(s string) string { return skillAngle.Replace(plainText(s)) }

// quoted is a string as a YAML double-quoted scalar: JSON strings are that.
func quoted(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}

// buildSkill is the SKILL.md of a skill page: `name` and `description` (the sentence under the title, which the page
// rules require) and, as `metadata`, where it comes from and until when it holds; then the page's text.
func buildSkill(p, body string) (skillFolder, error) {
	name, err := skillName(p)
	if err != nil {
		return skillFolder{}, err
	}
	text := strings.TrimSpace(frontmatter.Text(body))
	lines := strings.Split(text, "\n")
	if !skillTitleLine.MatchString(lines[0]) {
		return skillFolder{}, fmt.Errorf("%s: the page does not start with its title", p)
	}
	lede := ""
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) != "" {
			lede = strings.TrimSpace(l)
			break
		}
	}
	lede = oneLine(lede)
	if lede == "" || strings.HasPrefix(lede, "#") {
		return skillFolder{}, fmt.Errorf("%s: no sentence under the title to be the skill's description", p)
	}
	if utf8.RuneCountInString(lede) > skillMaxDesc {
		lede = string([]rune(lede)[:skillMaxDesc])
	}
	var b strings.Builder
	b.WriteString("---\nname: " + name + "\ndescription: " + quoted(lede) + "\n")
	fm := frontmatter.Fields(body)
	var meta []string
	for _, k := range skillMetaKeys {
		if v := strings.TrimSpace(fm[k]); v != "" {
			meta = append(meta, "  "+k+": "+quoted(oneLine(v)))
		}
	}
	if len(meta) > 0 {
		b.WriteString("metadata:\n" + strings.Join(meta, "\n") + "\n")
	}
	b.WriteString("---\n\n" + plainText(text) + "\n")
	return skillFolder{Path: p, Name: name, Text: b.String()}, nil
}
