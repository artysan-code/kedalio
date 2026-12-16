package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kedalio/core/memory"
)

const adsSkill = "---\norigin: a shop's ads, confirmed by the owner 2026-12-16\nuntil: 2027-06-30\n---\n# Paid ads for leads\n\n" +
	"How to run paid ads that bring leads, and when to use them <fast>.\n\nAnna Rossi's method raised earnings by 20%, tried on 10,000 leads. See [[skills/lead-forms|lead forms]] and [[notes/landing-pages]].\n\n> a quote\n"

func skillsInstance(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := memory.New(d, nil)
	for p, body := range map[string]string{
		"skills/paid-ads.md":    adsSkill,
		"skills/lead-forms.md":  "# Lead forms\n\nHow to make a form people finish.\n",
		"people/anna-rossi.md":  "---\nkind: entity\nis: person\naka: [Annie]\n---\n# Anna Rossi\n\nTaught the ads method.\n",
		"clients/acme.md":       "# Acme\n\nA client.\n",
		"projects/shop/card.md": "# shop\n\nThe shop.\n",
	} {
		if _, err := s.Write(context.Background(), p, body, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSkillsExportShowsTheCitedNamesAndWritesNothingUntilYes(t *testing.T) {
	data := skillsInstance(t)
	out := filepath.Join(t.TempDir(), "skills")
	var buf bytes.Buffer
	if err := runSkills(context.Background(), []string{"export", "-data", data, "-out", out}, &buf); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "2 skills") || !strings.Contains(got, "cites Anna Rossi (people/anna-rossi.md)") ||
		strings.Contains(got, "Acme") || !strings.Contains(got, "Nothing written") {
		t.Errorf("listing:\n%s", got)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the folder was made before the owner said yes")
	}
	buf.Reset()
	if err := runSkills(context.Background(), []string{"export", "-data", data, "-out", out, "-yes", "paid-ads"}, &buf); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "paid-ads", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		"---\nname: paid-ads\ndescription: \"How to run paid ads that bring leads, and when to use them fast.\"\nmetadata:\n  origin: \"a shop's ads, confirmed by the owner 2026-12-16\"\n  until: \"2027-06-30\"\n---\n",
		"# Paid ads for leads\n", "See lead forms and landing pages.", "> a quote",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("SKILL.md lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "[[") || strings.Contains(text, "kind:") {
		t.Errorf("links or front matter leaked:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(out, "lead-forms")); err == nil {
		t.Error("a skill that was not asked for was written")
	}
	// a skill already there is never overwritten, and nothing else is written either
	if err := runSkills(context.Background(), []string{"export", "-data", data, "-out", out, "-yes"}, &buf); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second export: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "lead-forms")); err == nil {
		t.Error("a refused export wrote part of its skills")
	}
	if err := runSkills(context.Background(), []string{"export", "-data", data, "nope"}, &buf); err == nil || !strings.Contains(err.Error(), "no skill named") {
		t.Errorf("unknown skill: %v", err)
	}
	if err := runSkills(context.Background(), nil, &buf); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("no subcommand: %v", err)
	}
}

func TestBuildSkillMakesAValidAgentSkill(t *testing.T) {
	nameRe := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	for p, want := range map[string]string{
		"skills/Paid Ads_v2.md":                      "paid-ads-v2",
		"competenze/progettazione.md":                "progettazione",
		"skills/" + strings.Repeat("a-", 40) + ".md": strings.Repeat("a-", 31) + "a",
	} {
		f, err := buildSkill(p, "# T\n\nWhat it is.\n")
		if err != nil || f.Name != want || !nameRe.MatchString(f.Name) || len(f.Name) > 64 {
			t.Errorf("%s: %q, %v (want %q)", p, f.Name, err, want)
		}
	}
	for p, body := range map[string]string{
		"skills/claude-tips.md": "# T\n\nWhat it is.\n",
		"skills/no-lede.md":     "# T\n",
		"skills/no-title.md":    "What it is.\n",
		"skills/heading.md":     "# T\n\n## Section\n",
	} {
		if _, err := buildSkill(p, body); err == nil {
			t.Errorf("%s was built", p)
		}
	}
	long := strings.Repeat("word ", 400)
	f, err := buildSkill("skills/long.md", "# T\n\n"+long+"\n")
	if err != nil || !strings.Contains(f.Text, "description: \"word") {
		t.Fatalf("long: %v", err)
	}
	line := strings.Split(f.Text, "\n")[2]
	if n := len([]rune(line)) - len("description: \"\""); n > 1024 {
		t.Errorf("description of %d runes", n)
	}
}

func TestCitedNamesIsWholeNamesOnly(t *testing.T) {
	ents := []memory.Info{{Path: "clients/meta.md", Title: "Meta", Kind: memory.KindEntity}, {Path: "projects/x/card.md", Title: "x", Kind: memory.KindEntity},
		{Path: "people/jo.md", Title: "Jo Li", Kind: memory.KindEntity, Aka: []string{"Joanna"}}}
	got := citedNames("The Metaverse is not Meta's ads; x is a variable; ask joanna.", ents)
	if len(got) != 2 || !strings.HasPrefix(got[0], "Jo Li") || !strings.HasPrefix(got[1], "Meta") {
		t.Errorf("cited = %v", got)
	}
}

func TestSkillExportRefusesADanglingLinkAndFlattensCardLinks(t *testing.T) {
	data := skillsInstance(t)
	out := t.TempDir()
	if err := os.Symlink(filepath.Join(out, "nowhere"), filepath.Join(out, "lead-forms")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := runSkills(context.Background(), []string{"export", "-data", data, "-out", out, "-yes", "paid-ads", "lead-forms", "paid-ads"}, &buf); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("a dangling link was passed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "paid-ads")); err == nil {
		t.Error("a part of the export was written")
	}
	if got := plainText("see [[clients/acme/card]] and [[projects/shop/card.md|the shop]]"); got != "see acme and the shop" {
		t.Errorf("plainText = %q", got)
	}
}
