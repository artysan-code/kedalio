package search

import (
	"context"
	"testing"
)

func TestRarityAWordOnFewPiecesWeighsMoreAnUnknownOneAsOneOnASinglePiece(t *testing.T) {
	ix := newTestIndex(t)
	for _, p := range []string{"a", "b", "c", "d", "e", "f"} {
		body := "# Page " + p + "\n\nThe garden plan."
		if p == "a" {
			body += " The boiler is loud."
		}
		ix.page(t, "notes/"+p+".md", "Page "+p, body)
	}
	got, err := ix.Rarity(context.Background(), []string{"garden", "boilers", "carbonara"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !(got["boilers"] > got["garden"]) {
		t.Errorf("boilers (one page, by its stem) %.2f, garden (every page) %.2f", got["boilers"], got["garden"])
	}
	if got["carbonara"] != got["boilers"] {
		t.Errorf("an unknown word %.2f, one on a single piece %.2f: want the same", got["carbonara"], got["boilers"])
	}
	if got["garden"] <= 0 {
		t.Errorf("a word on every piece weighs %.2f, want a little", got["garden"])
	}
}
