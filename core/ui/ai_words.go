package ui

import (
	"context"
	"net/http"
	"strings"

	"kedalio/core/ui/ai"
)

// The words of the answers from a model (ADR 0012), English and Italian. Errors from a provider are only ever one of the
// ai.err.* sentences below: what the provider said is never shown.

func init() {
	for k, v := range aiWords {
		cat[k] = v
	}
}

var aiWords = map[string][2]string{
	"t.ai":       {"Answers from a model", "Risposte da un modello"},
	"ai.chip":    {"Answers from a model", "Risposte da un modello"},
	"ai.chip.on": {"Model: %s", "Modello: %s"},
	"ai.intro": {"Off until you turn it on. When it is on, the chat shows an answer that a model writes from the pages your memory finds, above the same pages. The key is yours and stays on this computer.",
		"Spento finché non lo accendi. Da acceso, la chat mostra una risposta che un modello scrive dalle pagine che la tua memoria trova, sopra le stesse pagine. La chiave è tua e resta su questo computer."},
	"ai.provider":       {"Provider", "Fornitore"},
	"ai.base":           {"Address of the server (for example http://localhost:11434/v1)", "Indirizzo del server (per esempio http://localhost:11434/v1)"},
	"ai.localnet":       {"This server is on my local network", "Questo server è nella mia rete locale"},
	"ai.key":            {"API key", "Chiave API"},
	"ai.key.have":       {"A key ending in %s is saved. Leave this empty to keep it.", "È salvata una chiave che finisce con %s. Lascia vuoto per tenerla."},
	"ai.key.empty":      {"A local server may have no key.", "Un server locale può non avere chiave."},
	"ai.model":          {"Model", "Modello"},
	"ai.models":         {"List the models for this key", "Elenca i modelli di questa chiave"},
	"ai.save":           {"Save", "Salva"},
	"ai.remove":         {"Remove the key and the settings", "Togli la chiave e le impostazioni"},
	"ai.store.keychain": {"The key is kept in this computer's keychain.", "La chiave è tenuta nel portachiavi di questo computer."},
	"ai.store.memory": {"There is no keychain here: the key is kept in memory until you stop this page, and asked again next time. It is never written to a file.",
		"Qui non c'è un portachiavi: la chiave resta in memoria finché non fermi questa pagina, e sarà richiesta la prossima volta. Non viene mai scritta su un file."},
	"ai.store.env":    {"The key comes from the environment (KEDALIO_AI_KEY) and is not stored. Change it there.", "La chiave arriva dall'ambiente (KEDALIO_AI_KEY) e non viene salvata. Cambiala da lì."},
	"ai.consent.head": {"What leaves this computer", "Cosa esce da questo computer"},
	"ai.consent": {"When you ask a question, the question and what your memory finds for it go to %s (%s): for each of up to 8 pages its path, author and up to 1,500 characters of text, 6,000 in all, tasks and project cards included when they are found. Any page found may go. The memory is %s. The model has no tools; it writes text and nothing else.",
		"Quando fai una domanda, la domanda e ciò che la memoria trova vanno a %s (%s): per ognuna di al massimo 8 pagine il percorso, l'autore e fino a 1.500 caratteri di testo, 6.000 in tutto, compresi compiti e schede di progetto se li trova. Può partire qualsiasi pagina trovata. La memoria è %s. Il modello non ha strumenti: scrive testo e nient'altro."},
	"ai.agree":     {"I agree, for this memory", "Accetto, per questa memoria"},
	"ai.agreed":    {"You agreed for this memory. The chat now answers with the model.", "Hai accettato per questa memoria. La chat ora risponde con il modello."},
	"ai.needmodel": {"Choose a model to turn it on.", "Scegli un modello per accenderlo."},
	"ai.sent":      {"Sent in this run", "Inviato in questa sessione"},
	"ai.sent.none": {"Nothing yet.", "Ancora niente."},
	"ai.sent.row":  {"%s · %d pages, %d characters", "%s · %d pagine, %d caratteri"},
	"ai.saved":     {"Saved.", "Salvato."},
	"ai.removed":   {"Removed.", "Tolto."},
	"ai.models.n":  {"%d models found. Pick one.", "%d modelli trovati. Scegline uno."},
	"ai.off":       {"Answers from a model are off.", "Le risposte da un modello sono spente."},
	"ai.by":        {"Written by %s from these pages. It may be wrong: check the pages.", "Scritta da %s da queste pagine. Può sbagliare: controlla le pagine."},
	"ai.sentcount": {"%d pages, %d characters sent to the model", "%d pagine, %d caratteri inviati al modello"},
	"ai.writing":   {"The model is writing…", "Il modello sta scrivendo…"},
	"ai.cut":       {"The answer stopped before its end.", "La risposta si è fermata prima della fine."},

	"ai.err.key":         {"The key is wrong, or it may not use this model.", "La chiave è sbagliata, oppure non può usare questo modello."},
	"ai.err.credit":      {"The account has no credit left.", "L'account non ha più credito."},
	"ai.err.model":       {"This model was not found for your key.", "Questo modello non esiste per la tua chiave."},
	"ai.err.rate":        {"Too many requests: wait a moment and ask again.", "Troppe richieste: aspetta un momento e riprova."},
	"ai.err.unreachable": {"The provider could not be reached.", "Il fornitore non è raggiungibile."},
	"ai.err.empty":       {"The model sent no text. Try another model.", "Il modello non ha mandato testo. Prova un altro modello."},
	"ai.err.failed":      {"The provider could not answer.", "Il fornitore non ha potuto rispondere."},
	"ai.err.limit":       {"30 answers an hour is the limit: wait a while.", "Il limite è 30 risposte all'ora: aspetta un po'."},
	"ai.err.provider":    {"Choose a provider first.", "Scegli prima un fornitore."},
	"ai.err.keyneeded":   {"Give the key first.", "Dai prima la chiave."},
	"ai.err.keyform":     {"The key has a space or a character a key does not have.", "La chiave ha uno spazio o un carattere che in una chiave non c'è."},
	"ai.err.modelname":   {"The model name is not valid.", "Il nome del modello non è valido."},
	"ai.err.env":         {"The key comes from the environment: change it there.", "La chiave arriva dall'ambiente: cambiala da lì."},
	"ai.err.keychain":    {"The system keychain would not forget the key: remove it there.", "Il portachiavi del sistema non ha dimenticato la chiave: toglila da lì."},
	"ai.err.cut":         {"The model stopped at its limit: the answer may be unfinished.", "Il modello si è fermato al suo limite: la risposta può essere incompleta."},
	"ai.err.base":        {"The address must start with http:// or https://.", "L'indirizzo deve cominciare con http:// o https://."},
}

// aiJSKeys are the words the chat's script needs for an answer.
var aiJSKeys = []string{"ai.by", "ai.sentcount", "ai.writing", "ai.cut"}

// aiFormKeys are the words the settings script needs.
var aiFormKeys = []string{"ai.saved", "ai.removed", "ai.models.n", "ai.err.keyneeded", "ai.err.failed", "ai.needmodel", "ai.agreed"}

type aiProv struct {
	ID, Label string
	On        bool
}

type aiSent struct{ Row string }

// aiView is the settings screen.
type aiView struct {
	Providers                               []aiProv
	On, HasKey, Env, Durable, Agreed, Ready bool
	Compatible, LocalNet                    bool
	Provider, BaseURL, Host, Model, Last4   string
	Memory, Consent                         string
	Sent                                    []aiSent
}

func (s *Server) aiFill(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	st := s.ai.View()
	a := &v.AI
	a.On, a.HasKey, a.Env, a.Durable, a.LocalNet = st.On, st.HasKey, st.Env, st.Durable, st.LocalNet
	a.Provider, a.BaseURL, a.Host, a.Model, a.Last4, a.Memory = st.Provider, st.BaseURL, st.Host, st.Model, st.Last4, s.memoryLabel()
	a.Compatible = st.Provider == "compatible"
	for _, p := range aiProviders() {
		a.Providers = append(a.Providers, aiProv{p.ID, p.Label, p.ID == st.Provider})
	}
	state := s.aiState(v.L)
	a.Agreed, a.Ready = state["agreed"] == true, state["ready"] == true
	if c, ok := state["consent"].(string); ok {
		a.Consent = c
	}
	for _, rec := range s.recentSent() {
		a.Sent = append(a.Sent, aiSent{v.L.T("ai.sent.row", rec.At.Format("15:04"), len(rec.Pages), rec.Chars) + ": " + joinPaths(rec.Pages)})
	}
	return nil
}

func aiProviders() []ai.Provider { return ai.Providers }

// joinPaths is the paths of a list of pages, as one line.
func joinPaths(p []string) string { return strings.Join(p, ", ") }

// aiFormWords carries the words of the settings script, as the shell page does for its own.
func aiFormWords(l *loc) []mapWord {
	out := make([]mapWord, 0, len(aiFormKeys))
	for _, k := range aiFormKeys {
		out = append(out, mapWord{k, l.T(k)})
	}
	return out
}
