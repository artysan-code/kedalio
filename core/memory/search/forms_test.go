package search

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestFormsAreTheOnesTheIndexHoldsOfAWordItDoesNot(t *testing.T) {
	ix := newTestIndex(t)
	ix.page(t, "p/marta.md", "Marta", "Marta è allergica alle noci.")
	ix.page(t, "p/dario.md", "Dario", "Dario prenota il treno. Il nocivo resta fuori.")
	got, err := ix.Forms(context.Background(), []string{"allergie", "noce", "treni", "treno", "zebra"})
	if err != nil {
		t.Fatal(err)
	}
	for w, want := range map[string][]string{"allergie": {"allergica"}, "noce": {"noci"}, "treni": {"treno"}, "zebra": {}} {
		if !slices.Equal(got[w], want) {
			t.Errorf("%s: %v, want %v", w, got[w], want)
		}
	}
	if f, ok := got["treno"]; ok {
		t.Errorf("a word the memory holds is found by itself, got its forms %v", f)
	}
}

func TestSearchFindsAPageByAnotherFormOfItsWords(t *testing.T) {
	ix := newTestIndex(t)
	ix.page(t, "p/marta.md", "Marta", "Marta è allergica alle noci.")
	ix.page(t, "p/mail.md", "Mail", "Preference: in mails to clients, no exclamation marks.")
	ix.page(t, "p/other.md", "Other", "Nothing to see here.")
	for q, want := range map[string]string{"allergie": "p/marta.md", "noce": "p/marta.md", "mail preferences": "p/mail.md", "allergie degli ospiti": "p/marta.md"} {
		ans, err := ix.Search(context.Background(), q, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(ans.Results) == 0 || ans.Results[0].Path != want {
			t.Errorf("%q: %+v, want %s first", q, ans.Results, want)
		}
	}
}

// The owner's database starts under every version: the list of its words is a table of the connection, never of the file.
func TestFormsLeaveNothingInTheDatabase(t *testing.T) {
	ix := newTestIndex(t)
	ix.page(t, "p/marta.md", "Marta", "Marta è allergica alle noci.")
	if _, err := ix.Forms(context.Background(), []string{"allergie"}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := ix.db.QueryRow("select count(*) from main.sqlite_schema where name like '%vocab%'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d tables of the vocabulary in the database", n)
	}
}

func TestFormsOfATextPastedWholeAreNotSoughtWordByWord(t *testing.T) {
	ix := newTestIndex(t)
	ix.page(t, "p/marta.md", "Marta", "Marta è allergica alle noci.")
	var q []string
	for i := range 400 {
		q = append(q, "parola"+strconv.Itoa(i))
	}
	got, err := ix.Forms(context.Background(), append(q, "allergie"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > formWords || len(got["allergie"]) != 0 {
		t.Errorf("%d words looked at, at most %d", len(got), formWords)
	}
}

// A word said again weighs as it always did, and its forms are asked for once: a hundred times the word was a hundred times
// all of its forms.
func TestAWordSaidAgainBringsItsFormsOnce(t *testing.T) {
	got := matchExpression("allergie e allergie", map[string][]string{"allergie": {"allergica", "allergico"}})
	if want := `("allergie"* OR "allergica" OR "allergico") OR "e" OR "allergie"*`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got := matchExpression(strings.Repeat("noce ", 5000), nil); strings.Count(got, "noce") != wordAgain {
		t.Errorf("one word asked for %d times", strings.Count(got, "noce"))
	}
	ix := newTestIndex(t)
	ix.page(t, "p/noci.md", "Allergia alle noci", "Marta le evita.")
	ix.page(t, "p/altro.md", "Altro", "Niente da vedere.")
	forms, err := ix.Forms(context.Background(), []string{"allergie"})
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := ix.byTitle(context.Background(), "allergie allergie", forms, Options{}); err != nil || len(ids) == 0 {
		t.Errorf("the title is not found by a word said twice: %v, %v", ids, err)
	}
}

// «dove» says nothing of what is asked: a memory that lacks it is not searched for «dovere».
func TestAWordThatSaysNothingHasNoFormsToLookFor(t *testing.T) {
	ix := newTestIndex(t)
	ix.page(t, "p/regole.md", "Regole", "Il dovere di chi arriva.")
	got, err := ix.Forms(context.Background(), []string{"dove", "doveri"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["dove"]; ok || !slices.Equal(got["doveri"], []string{"dovere"}) {
		t.Errorf("%v", got)
	}
}
