package mcp

import "testing"

// a question that may hold a secret keeps no text, also when the secret is said in plain words; an ordinary one is kept,
// or the list of what the memory lacks would be empty.
func TestQuestionSecret(t *testing.T) {
	s := newOpsRig(t).srv
	for _, q := range []string{
		"la " + "password del wifi è pippo",
		"la " + "password del wifi è Tr0ub4dor pelicani",
		"il PIN della carta",
		"mot de " + "passe du serveur",
		"quetzal Zk3pQ9vXw7LmN2rT8yBcD4fGh6Jk1Ws5",
		"quetzal abcdefghijklmnopqrstuvwxyzabcdef",
		"il codice della porta è 4471",
		"was ist der " + "Schlüssel 99172",
	} {
		if !s.questionSecret(q) {
			t.Errorf("%q would be kept", q)
		}
	}
	for _, q := range []string{
		"what is the token budget of recall?",
		"chi rivede il codice delle fatture?",
		"riunione del 2026-03-14 con alice",
		"where is notes/projects/alpha.md",
		"see https://example.com/docs/guide2",
		"why did we pick Postgres 18?",
		"cosa abbiamo deciso per la v1.7.0",
	} {
		if s.questionSecret(q) {
			t.Errorf("%q would be lost", q)
		}
	}
}
