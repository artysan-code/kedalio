package ui

// The words of the app's shell (the question, the Map behind it, the command palette), English and Italian, added to the
// page's catalogue. The script has no text of its own: the page carries the words in shellJSKeys.

func init() {
	for k, v := range shellWords {
		cat[k] = v
	}
}

var shellWords = map[string][2]string{
	"shell.ask":            {"Ask your memory", "Chiedi alla tua memoria"},
	"shell.ask.hint":       {"Type a word from your pages, then Enter. Click outside to see the Map.", "Scrivi una parola delle tue pagine, poi Invio. Clicca fuori per vedere la Mappa."},
	"shell.ask.hint.nomap": {"Type a word from your pages, then Enter.", "Scrivi una parola delle tue pagine, poi Invio."},
	"shell.enter":          {"Enter", "Invio"},
	"shell.chips":          {"Other screens", "Altre schermate"},
	"shell.cmd":            {"Commands", "Comandi"},
	"shell.cmd.label":      {"Commands (%s)", "Comandi (%s)"},
	"shell.list":           {"See as a list", "Vedi come elenco"},
	"shell.home":           {"Ask a question", "Fai una domanda"},
	"shell.fullmap":        {"The Map, full screen", "La Mappa a tutto schermo"},
	"shell.pill.ask":       {"Question", "Domanda"},
	"shell.pill.list":      {"List", "Elenco"},

	"shell.canvas":  {"Map of the memory. Drag to turn it, wheel or pinch to zoom, arrow keys move between linked pages, Enter opens the page, Escape goes back to the question.", "Mappa della memoria. Trascina per ruotarla, rotella o pizzico per ingrandire, le frecce passano tra pagine collegate, Invio apre la pagina, Esc torna alla domanda."},
	"shell.type":    {"Type to ask", "Scrivi per chiedere"},
	"shell.scrim":   {"Show the Map", "Mostra la Mappa"},
	"shell.few":     {"Only a few pages so far: the Map grows with the memory.", "Per ora poche pagine: la Mappa cresce con la memoria."},
	"shell.loading": {"The Map is on its way…", "La Mappa sta arrivando…"},

	"shell.map.too-old":    {"The Map needs a newer server. The question and the other screens work; the pages are in the list.", "La Mappa richiede un server più recente. La domanda e le altre schermate funzionano; le pagine sono nell'elenco."},
	"shell.map.needs-full": {"The Map needs full access: sign in again with full access to see it. The pages are in the list.", "La Mappa richiede l'accesso completo: accedi di nuovo con accesso completo per vederla. Le pagine sono nell'elenco."},
	"shell.map.slow":       {"The server is slow to answer, so the Map is not here yet. The pages are in the list.", "Il server risponde lentamente, quindi la Mappa non c'è ancora. Le pagine sono nell'elenco."},
	"shell.map.error":      {"The Map could not be read. The question and the other screens work; the pages are in the list.", "Non sono riuscito a leggere la Mappa. La domanda e le altre schermate funzionano; le pagine sono nell'elenco."},
	"shell.map.nowebgl":    {"This browser cannot draw the Map (it needs WebGL2). The pages are in the list.", "Questo browser non riesce a disegnare la Mappa (serve WebGL2). Le pagine sono nell'elenco."},

	"shell.empty.title": {"Nothing in the memory yet", "Ancora niente nella memoria"},

	"shell.found.one":   {"%d page found", "%d pagina trovata"},
	"shell.found.other": {"%d pages found", "%d pagine trovate"},
	"shell.found.none":  {"No page has these words. Try another word.", "Nessuna pagina contiene queste parole. Prova con un'altra parola."},
	"shell.found.more":  {"and %d more, lit on the Map", "e altre %d, accese sulla Mappa"},
	"shell.found.fail":  {"The search did not work just now.", "La ricerca non ha funzionato in questo momento."},
	"shell.searching":   {"Searching…", "Cerco…"},

	"shell.pv":         {"Page preview", "Anteprima della pagina"},
	"shell.pv.open":    {"Open the page", "Apri la pagina"},
	"shell.pv.close":   {"Close", "Chiudi"},
	"shell.pv.links":   {"Links", "Legami"},
	"shell.pv.none":    {"No links yet.", "Nessun legame ancora."},
	"shell.pv.notext":  {"No text on this page yet.", "Questa pagina non ha ancora testo."},
	"shell.pv.near":    {"Neighbours", "Vicini"},
	"shell.pv.updated": {"changed %s", "modificata il %s"},

	"shell.pal":             {"Commands", "Comandi"},
	"shell.pal.input":       {"Go to a screen or find a page", "Vai a una schermata o trova una pagina"},
	"shell.pal.ph":          {"Go to… or find a page…", "Vai a… o trova una pagina…"},
	"shell.pal.go":          {"Go to", "Vai a"},
	"shell.pal.pages":       {"Pages", "Pagine"},
	"shell.pal.actions":     {"Actions", "Azioni"},
	"shell.pal.none":        {"Nothing found", "Non ho trovato niente"},
	"shell.pal.keys":        {"↑ ↓ choose · Enter open · Esc close", "↑ ↓ scegli · Invio apri · Esc chiudi"},
	"shell.pal.searching":   {"Searching the pages…", "Cerco tra le pagine…"},
	"shell.pal.search":      {"Search the pages for «%s»", "Cerca nelle pagine «%s»"},
	"shell.pal.count.one":   {"%d result", "%d risultato"},
	"shell.pal.count.other": {"%d results", "%d risultati"},

	"shell.list.title":  {"Pages by area", "Pagine per area"},
	"shell.list.filter": {"Filter the pages", "Filtra le pagine"},
	"shell.list.none":   {"No page matches.", "Nessuna pagina corrisponde."},
	"shell.list.more":   {"%d more pages are in the Pages screen.", "Altre %d pagine sono nella schermata Pagine."},
	"shell.list.close":  {"Close the list", "Chiudi l'elenco"},

	"shell.live": {"On the Map: %s", "Sulla Mappa: %s"},
}

// shellJSKeys are the words the script needs; the page carries them.
var shellJSKeys = []string{
	"shell.canvas", "shell.type", "shell.few", "shell.loading", "shell.cmd.label",
	"shell.map.nowebgl", "shell.map.error", "shell.map.slow", "shell.ask.hint.nomap",
	"shell.found.one", "shell.found.other", "shell.found.none", "shell.found.more", "shell.found.fail", "shell.searching",
	"shell.pv", "shell.pv.open", "shell.pv.close", "shell.pv.links", "shell.pv.none", "shell.pv.notext", "shell.pv.near", "shell.pv.updated",
	"shell.pal", "shell.pal.input", "shell.pal.ph", "shell.pal.go", "shell.pal.pages", "shell.pal.actions", "shell.pal.none", "shell.pal.searching", "shell.pal.search", "shell.pal.count.one", "shell.pal.count.other",
	"shell.list.none", "shell.list.close", "shell.live", "shell.home", "shell.fullmap", "shell.list", "map.nolinks", "map.area.root",
	"nav.pages", "nav.due", "nav.unanswered", "nav.activity", "nav.map",
}
