package memory

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"kedalio/core/memory/words"
	"time"
)

// A language is added by one file; this is what every one must define, so a missing phrase fails here and not in a
// diary page.
func TestEveryLanguageDefinesEveryKey(t *testing.T) {
	if len(Languages()) < 6 {
		t.Fatalf("languages: %s", LanguageList())
	}
	ph := regexp.MustCompile(`\{\w+\}`)
	folder := regexp.MustCompile(`^[a-z]+$`)
	en := languages["en"]
	seenAreas := map[Areas]string{}
	for _, l := range Languages() {
		v := reflect.ValueOf(*l)
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).IsZero() {
				t.Errorf("%s: %s is empty", l.Code, v.Type().Field(i).Name)
			}
		}
		for _, w := range append(l.Days[:], l.Months[:]...) {
			if w == "" {
				t.Errorf("%s: a weekday or month is empty", l.Code)
			}
		}
		for _, name := range []string{l.Areas.Self, l.Areas.Projects, l.Areas.Clients, l.Areas.People, l.Areas.Notes, l.Areas.Diary, l.Areas.Inbox, l.Weeks} {
			if !folder.MatchString(name) {
				t.Errorf("%s: folder %q is not lowercase ASCII", l.Code, name)
			}
		}
		if l.Areas.Inbox != "inbox" {
			t.Errorf("%s: the inbox folder is inbox", l.Code)
		}
		if other, dup := seenAreas[l.Areas]; dup {
			t.Errorf("%s has the area names of %s", l.Code, other)
		}
		seenAreas[l.Areas] = l.Code
		for name, p := range map[string][2]string{"DiaryLede": {l.DiaryLede, en.DiaryLede}, "Closed": {l.Closed, en.Closed}} {
			if g, w := strings.Join(ph.FindAllString(p[0], -1), " "), strings.Join(ph.FindAllString(p[1], -1), " "); g != w {
				t.Errorf("%s: %s has placeholders %q, want %q", l.Code, name, g, w)
			}
		}
		for _, p := range []string{"{weekday}", "{day}", "{month}", "{year}"} {
			if !strings.Contains(l.DateFmt, p) {
				t.Errorf("%s: DateFmt lacks %s", l.Code, p)
			}
		}
		if LanguageOf(l.Areas) != l || LanguageNamed(l.Name) != l {
			t.Errorf("%s is not found by its areas or name", l.Code)
		}
	}
}

func TestLongDate(t *testing.T) {
	d := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	for code, want := range map[string]string{
		"it": "martedì 3 novembre 2026", "en": "Tuesday 3 November 2026", "es": "martes 3 de noviembre de 2026",
		"fr": "mardi 3 novembre 2026", "de": "Dienstag, 3. November 2026", "pt": "terça-feira, 3 de novembro de 2026",
	} {
		if got := languages[code].LongDate(d); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}

func TestFindLanguage(t *testing.T) {
	for in, want := range map[string]string{"it": "it", "Italian": "it", "Italiano": "it", " ES ": "es", "pt_BR.UTF-8": "pt", "fr-FR": "fr",
		"German": "de", "english": "en", "en_US:en": "en"} {
		if l, ok := FindLanguage(in); !ok || l.Code != want {
			t.Errorf("FindLanguage(%q) = %v %v, want %s", in, l, ok, want)
		}
	}
	for _, in := range []string{"", "klingon", "xx"} {
		if _, ok := FindLanguage(in); ok {
			t.Errorf("FindLanguage(%q) found one", in)
		}
	}
	if LanguageNamed("whatever").Code != "en" || LanguageOf(Areas{}).Code != "en" {
		t.Error("an unknown name or areas read as English")
	}
}

func TestEveryLanguageHasItsWordForms(t *testing.T) {
	for _, l := range Languages() {
		w, ok := words.Languages[l.Code]
		if !ok || len(w.Families) == 0 || w.Common == "" && l.Code != "it" && l.Code != "en" {
			t.Errorf("%s: a search with no model finds a fact only in the words it was written in: add its forms to core/memory/words", l.Name)
		}
	}
}
