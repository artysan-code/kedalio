package ui

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/instance"
	"kedalio/protocol"
)

// TestShellSeed fills an empty data folder with an invented memory, for the browser scripts that run the whole program on
// it (`kedalio-core ui -data=<folder> -no-open`): KEDALIO_SHELL_SEED=<folder>, KEDALIO_SHELL_PAGES (default 600),
// KEDALIO_SHELL_LANG (italian or english). Nobody and nothing real is in it.
func TestShellSeed(t *testing.T) {
	dir := os.Getenv("KEDALIO_SHELL_SEED")
	if dir == "" {
		t.Skip("set KEDALIO_SHELL_SEED to an empty folder to write an invented memory into it")
	}
	n, perr := strconv.Atoi(os.Getenv("KEDALIO_SHELL_PAGES"))
	if perr != nil {
		n = 600
	}
	lang := os.Getenv("KEDALIO_SHELL_LANG")
	if lang == "" {
		lang = "italian"
	}
	ctx, cancel := context.WithCancel(context.Background())
	inst, err := instance.Options{Data: dir, Stdio: true, Language: lang, Zone: "UTC", Version: "test"}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	done := make(chan struct{})
	go func() { inst.Serve(ctx, st); close(done) }()
	cs, err := newClient("seed").Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &session{cs}
	defer func() { cs.Close(); cancel(); <-done; inst.Close() }()

	write := func(path, body string) {
		t.Helper()
		zero := 0
		if _, err := s.Call(ctx, "memory_write", protocol.MemoryWrite{Op: "write", Path: path, Body: body, BaseRev: &zero}); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
	}
	rng := rand.New(rand.NewSource(11))
	areas := []string{"progetti", "persone", "clienti", "viaggi", "orto", "casa", "finanze", "salute", "idee", "letture", "riunioni", "strumenti"}
	nouns := []string{"Fattura", "Preventivo", "Backup", "Ricetta", "Itinerario", "Contratto", "Pomodori", "Bolletta", "Appunti", "Libro", "Riunione", "Script", "Piano", "Archivio", "Budget", "Fave", "Portogallo"}
	adjs := []string{"di marzo", "nuovo", "vecchio", "per Torino", "con Alice", "interno", "urgente", "annuale", "di prova", "condiviso"}
	paths := make([]string, n)
	for i := range paths {
		paths[i] = fmt.Sprintf("%s/%s-%d", areas[rng.Intn(len(areas))], "p", i)
	}
	if n >= 4 {
		paths[0], paths[1], paths[2], paths[3] = "progetti/app-fatture", "orto/fave", "viaggi/portogallo", "persone/alice"
	}
	for i, p := range paths {
		title := nouns[rng.Intn(len(nouns))] + " " + adjs[rng.Intn(len(adjs))]
		if i == 0 {
			title = "Architettura di App fatture"
		}
		body := "# " + title + "\n\nLa " + nouns[rng.Intn(len(nouns))] + " si controlla ogni mese: " + adjs[rng.Intn(len(adjs))] + ".\n"
		for k := 0; k < 1+rng.Intn(3); k++ {
			// most links stay in the area
			j := rng.Intn(n)
			if rng.Intn(4) > 0 {
				j = (i + 1 + rng.Intn(8)) % n
			}
			body += "Vedi [[" + paths[j] + "]].\n"
		}
		if i%40 == 5 {
			body = "---\nuntil: 2026-11-30\n---\n" + body
		}
		write(p+".md", body)
	}
	for range 2 {
		s.Call(ctx, "memory_recall", protocol.MemoryRecall{Query: "chi cura la base lunare", Mode: "search", Limit: 5})
	}
	s.Call(ctx, "memory_recall", protocol.MemoryRecall{Query: "una domanda senza risposta", Mode: "search", Limit: 5})
}
