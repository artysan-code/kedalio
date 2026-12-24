package search

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"kedalio/core/memory/words"
)

const (
	// formsMax is the most other forms of one word a search looks for, the most used first.
	formsMax = 24
	// formWords is how many words of a query are looked at for their forms: a text pasted whole has its words as they are.
	formWords = 40
)

// Forms are, for each word the index does not hold as it is written, the other forms of it that it does (package words): a
// fact written «è allergica alle noci» is found by «allergie» and by «noce». Only for those: a word the memory uses finds its
// pages by itself, and a question made of such words is answered as if there were no forms (with every word widened, 14 of
// 84 real questions lost their answer or their place). The words are read from the index itself through a temporary table of
// the connection: the database stays as every version knows it. A word that says nothing («dove») has no forms to look for:
// «dovere» is another subject.
func (ix *Index) Forms(ctx context.Context, query []string) (map[string][]string, error) {
	conn, err := ix.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "create virtual table if not exists temp.search_vocab using fts5vocab(main, search_chunks_fts, row)"); err != nil {
		return nil, err
	}
	type form struct {
		term string
		n    int
	}
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, w := range query {
		f := words.Fold(w)
		if seen[w] || len(f) < 2 || words.Common("it", f) || words.Common("en", f) {
			continue
		}
		if seen[w] = true; len(seen) > formWords {
			break
		}
		var held int
		m := `"` + w + `"`
		if utf8.RuneCountInString(w) >= prefixMin {
			m += "*"
		}
		if err := conn.QueryRowContext(ctx, "select exists (select 1 from search_chunks_fts where search_chunks_fts match ?)", m).Scan(&held); err != nil {
			return nil, err
		}
		if held != 0 {
			continue
		}
		var found []form
		take := func(where string, args ...any) error {
			rows, err := conn.QueryContext(ctx, "select term, doc from temp.search_vocab where "+where, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var x form
				if err := rows.Scan(&x.term, &x.n); err != nil {
					return err
				}
				if t := words.Fold(x.term); t != f && words.Related(f, t) && !slices.ContainsFunc(found, func(y form) bool { return y.term == x.term }) {
					found = append(found, x)
				}
			}
			return rows.Err()
		}
		for _, s := range words.Starts(f) {
			if err := take("term >= ? and term < ?", s, s+"\U0010ffff"); err != nil {
				return nil, err
			}
		}
		for _, l := range words.Listed(f) {
			if err := take("term = ?", l); err != nil {
				return nil, err
			}
		}
		slices.SortFunc(found, func(a, b form) int { return cmp.Or(b.n-a.n, strings.Compare(a.term, b.term)) })
		terms := []string{}
		for _, x := range found[:min(formsMax, len(found))] {
			terms = append(terms, x.term)
		}
		out[w] = terms
	}
	return out, nil
}

// queryWords is the most words of a query the index is asked for: past them it is a text, and an expression of thousands of
// words is one the index refuses.
const queryWords = 400

// wordsOf are a query's words as the index is asked for them.
func wordsOf(q string) []string { return terms.FindAllString(strings.ToLower(q), queryWords) }
