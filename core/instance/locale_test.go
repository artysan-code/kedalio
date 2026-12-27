package instance

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
)

// startWith opens the instance, reads what it settled on and closes it again.
func startWith(t *testing.T, o Options) (lang, zone string, areas memory.Areas) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		if err := inst.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	return inst.Language, inst.Zone, inst.store.Areas
}

func TestNewDatabaseDefaultsToEnglishAndTheHostZone(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	o := testOptions(t.TempDir())
	o.Language = ""
	lang, zone, areas := startWith(t, o)
	if lang != "English" || zone != "Asia/Tokyo" || areas != memory.AreasEN {
		t.Fatalf("got %q %q %v", lang, zone, areas)
	}
	// stored: a later start under another TZ and no flags keeps what the database was made with
	t.Setenv("TZ", "America/New_York")
	if lang, zone, _ = startWith(t, o); lang != "English" || zone != "Asia/Tokyo" {
		t.Fatalf("second start: %q %q", lang, zone)
	}
}

func TestNewDatabaseInEveryShippedLanguageAndRefusedOtherwise(t *testing.T) {
	for _, l := range memory.Languages() {
		o := testOptions(t.TempDir())
		o.Language = strings.ToUpper(l.Code) // a code, in any case, as -language takes it
		lang, _, areas := startWith(t, o)
		if lang != l.Name || areas != l.Areas {
			t.Errorf("%s: got %q %v", l.Code, lang, areas)
		}
		o.Language = ""
		if lang, _, areas = startWith(t, o); lang != l.Name || areas != l.Areas {
			t.Errorf("%s reopened: got %q %v", l.Code, lang, areas)
		}
	}
	o := testOptions(t.TempDir())
	o.Language = "Klingon"
	_, err := o.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Klingon") || !strings.Contains(err.Error(), "Spanish (es)") {
		t.Fatalf("an unknown language: %v", err)
	}
}

func TestNewDatabaseTakesTheChosenLanguageAndZone(t *testing.T) {
	o := testOptions(t.TempDir())
	o.Language, o.Zone = "Italian", "Europe/Rome"
	lang, zone, areas := startWith(t, o)
	if lang != "Italian" || zone != "Europe/Rome" || areas != memory.AreasIT {
		t.Fatalf("got %q %q %v", lang, zone, areas)
	}
	o.Language, o.Zone = "", ""
	if lang, zone, areas = startWith(t, o); lang != "Italian" || zone != "Europe/Rome" || areas != memory.AreasIT {
		t.Fatalf("reopened: %q %q %v", lang, zone, areas)
	}
}

// forgetLocale puts a database back as the code before 1.0 left it: the memory's tables, nothing about language or zone.
func forgetLocale(t *testing.T, o Options) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// such a database has pages: an empty one is a new one
	if _, err := inst.store.Write(ctx, "notes/old.md", "# Old\n\nA page from before.\n", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := inst.DB.Exec("delete from memory_meta where k in ('language', 'zone')"); err != nil {
		t.Fatal(err)
	}
	stop()
	if err := inst.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitZoneOverridesTheStoredOne(t *testing.T) {
	o := testOptions(t.TempDir())
	o.Zone = "Europe/Rome"
	startWith(t, o)
	o.Zone = "Asia/Tokyo"
	if _, zone, _ := startWith(t, o); zone != "Asia/Tokyo" {
		t.Fatalf("override: %q", zone)
	}
	o.Zone = ""
	if _, zone, _ := startWith(t, o); zone != "Europe/Rome" {
		t.Fatalf("the override is for that run only: %q", zone)
	}
}

func TestUnknownZoneIsRefused(t *testing.T) {
	o := testOptions(t.TempDir())
	o.Zone = "Mars/Olympus"
	if _, err := o.Start(context.Background()); err == nil {
		t.Fatal("started on an unknown zone")
	}
}

// The plugin and the compose file pass the language on every start, and a shell may hold a value that is none of the
// shipped ones ("C.UTF-8"): a database that stores its language must start anyway.
func TestStoredLanguageStartsWhateverTheSettingIsAndWarns(t *testing.T) {
	for _, asked := range []string{"C.UTF-8", "POSIX", "Deutsch", "Klingon"} {
		o := testOptions(t.TempDir())
		o.Language = "Italian"
		startWith(t, o)
		var logs bytes.Buffer
		old := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		o.Language = asked
		lang, _, areas := startWith(t, o)
		slog.SetDefault(old)
		if lang != "Italian" || areas != memory.AreasIT {
			t.Errorf("%q: got %q %v", asked, lang, areas)
		}
		if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), asked) {
			t.Errorf("%q: no warning in %q", asked, logs.String())
		}
	}
}

// A database from before the language was stored is decided as 1.4.0 did: Italian for "it" and "Italian…", English
// for anything else, never one of the languages added since.
func TestLegacyDatabaseWithoutLanguageDecidesAsBefore(t *testing.T) {
	for _, c := range []struct{ asked, want string }{
		{"C.UTF-8", "English"}, {"Deutsch", "English"}, {"de", "English"}, {"es", "English"}, {"", "English"},
		{"it", "Italian"}, {"Italian", "Italian"},
	} {
		o := testOptions(t.TempDir())
		startWith(t, o)
		forgetLocale(t, o)
		o.Language = c.asked
		if lang, _, _ := startWith(t, o); lang != c.want {
			t.Errorf("%q: got %q, want %q", c.asked, lang, c.want)
		}
	}
}

func TestHostZoneNameReadsTZThenTheSystem(t *testing.T) {
	t.Setenv("TZ", "Europe/Paris")
	if got := hostZoneName(); got != "Europe/Paris" {
		t.Fatalf("TZ: %q", got)
	}
	t.Setenv("TZ", "")
	got := hostZoneName()
	if _, err := time.LoadLocation(got); err != nil || got == "" || got == "Local" {
		t.Fatalf("system: %q %v", got, err)
	}
}
