package memory

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestWeightsWithOverridesByNameAndLeavesTheRestAlone(t *testing.T) {
	w, err := DefaultRecallWeights.With(map[string]float64{"damping": 0.25, "FullMax": 2, "HubFocus": 0})
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultRecallWeights
	want.Damping, want.FullMax, want.HubFocus = 0.25, 2, 0
	if !reflect.DeepEqual(w, want) {
		t.Errorf("got %+v, want %+v", w, want)
	}
	if DefaultRecallWeights.Damping != 0.4 {
		t.Error("With changed the receiver's source")
	}
}

func TestWeightsWithRefusesAnUnknownNameAndANonIntegerCount(t *testing.T) {
	if _, err := DefaultRecallWeights.With(map[string]float64{"nope": 1}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown name: %v", err)
	}
	if _, err := DefaultRecallWeights.With(map[string]float64{"Seeds": 2.5}); err == nil {
		t.Error("a count of 2.5 was accepted")
	}
}

func TestParseWeightsReadsNameValuePairs(t *testing.T) {
	got, err := ParseWeights("Damping=0.3, FullMax=2")
	if err != nil || !reflect.DeepEqual(got, map[string]float64{"Damping": 0.3, "FullMax": 2}) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"Damping", "Damping=x", "=1"} {
		if _, err := ParseWeights(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if got, err := ParseWeights(""); err != nil || len(got) != 0 {
		t.Errorf("empty: %v, %v", got, err)
	}
}

func TestWeightNamesListsEveryField(t *testing.T) {
	names := WeightNames()
	if len(names) != reflect.TypeOf(RecallWeights{}).NumField() || names[0] != "Damping" {
		t.Errorf("names = %v", names)
	}
}

func TestRecallTakesItsWeightsFromTheOptionsAndDefaultsWithoutThem(t *testing.T) {
	s, ix := recallStore(t)
	for i := 0; i < 8; i++ {
		write(t, s, fmt.Sprintf("notes/espresso-%d.md", i), pageOf(fmt.Sprintf("Espresso %d", i), "Espresso beans, ground fresh."))
	}
	def := recall(t, s, ix, "espresso beans", RecallOptions{Budget: 6000})
	if len(def.Pages) < 2 {
		t.Fatalf("the default pack has %d pages in full: the test needs more than one", len(def.Pages))
	}
	same := recall(t, s, ix, "espresso beans", RecallOptions{Budget: 6000, Weights: &DefaultRecallWeights})
	if !reflect.DeepEqual(shown(same), shown(def)) {
		t.Errorf("explicit defaults changed the pack: %v vs %v", shown(same), shown(def))
	}
	two := DefaultRecallWeights
	two.FullMax = 2
	full := 0
	for _, p := range recall(t, s, ix, "espresso beans", RecallOptions{Budget: 6000, Weights: &two}).Pages {
		if !p.Near {
			full++
		}
	}
	if full != 2 {
		t.Errorf("FullMax 2 gave %d pages in full", full)
	}
}

func TestWeightsOfTheFinalOrderHaveTheirDefaultsAndCanBeSetByName(t *testing.T) {
	if DefaultRecallWeights.TitleBonus != 0.8 || DefaultRecallWeights.SeedBoost != 0.3 || DefaultRecallWeights.SkillBoost != 0.5 {
		t.Errorf("defaults: title %v, seed %v, skill %v", DefaultRecallWeights.TitleBonus, DefaultRecallWeights.SeedBoost, DefaultRecallWeights.SkillBoost)
	}
	w, err := DefaultRecallWeights.With(map[string]float64{"titlebonus": 0.3, "SeedBoost": 0})
	if err != nil || w.TitleBonus != 0.3 || w.SeedBoost != 0 {
		t.Errorf("got %+v, %v", w, err)
	}
}
