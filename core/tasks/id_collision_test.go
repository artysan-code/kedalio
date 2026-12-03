package tasks

import "testing"

// fixedDraws makes the book's random part the given bytes, one value per draw, the last one repeating.
func fixedDraws(b *Book, draws ...byte) {
	i := 0
	b.randRead = func(p []byte) {
		p[0], p[1], p[2] = 0, 0, draws[min(i, len(draws)-1)]
		i++
	}
}

func TestAddRedrawsOnIDCollision(t *testing.T) {
	b := newBook(t)
	fixedDraws(b, 1, 1, 2)
	first := mustAdd(t, b, Input{Title: "first"})
	second := mustAdd(t, b, Input{Title: "second"})
	if first.ID != "t-20261026-000001" || second.ID != "t-20261026-000002" {
		t.Fatalf("ids = %s, %s", first.ID, second.ID)
	}
	got, err := b.Get(ctx, first.ID)
	if err != nil || got == nil || got.Title != "first" {
		t.Fatalf("existing task overwritten: %+v, %v", got, err)
	}
}

func TestAddGivesUpAfterMaxIDTries(t *testing.T) {
	b := newBook(t)
	fixedDraws(b, 1)
	mustAdd(t, b, Input{Title: "first"})
	if _, err := b.Add(ctx, Input{Title: "second"}); err == nil {
		t.Fatal("want an error when every id is taken")
	}
	got, _ := b.Get(ctx, "t-20261026-000001")
	if got == nil || got.Title != "first" {
		t.Fatalf("existing task overwritten: %+v", got)
	}
}
