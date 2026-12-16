package ui

// The words of the «Map» screen, English and Italian, added to the page's catalogue (i18n.go is not edited for them).

func init() {
	for k, v := range mapWords {
		cat[k] = v
	}
}

var mapWords = map[string][2]string{
	"map.state.empty": {"Nothing here yet: the map fills as the memory grows.", "Ancora niente qui: la mappa si riempie man mano che la memoria cresce."},
	"map.nolinks":     {"No page links to another yet, so the points are only grouped by area.", "Nessuna pagina ne collega un'altra: i punti sono solo raggruppati per area."},
	"map.more":        {"Showing the %d most linked of %d pages.", "Mostro le %d pagine più collegate su %d."},
	"map.desc":        {"%d pages in %d areas, with %d links between them. Each page is a point: bigger when it has more links, close to the others of its area.", "%d pagine in %d aree, con %d legami tra loro. Ogni pagina è un punto: più grande se ha più legami, vicino alle altre della sua area."},
	"map.canvas":      {"Map of the memory. Arrow keys go from one linked page to another, Enter opens its preview, plus and minus zoom, zero fits everything, slash searches, Escape closes.", "Mappa della memoria. Le frecce passano da una pagina collegata all'altra, Invio apre l'anteprima, più e meno zoomano, zero mostra tutto, barra obliqua cerca, Esc chiude."},
	"map.stage":       {"The map", "La mappa"},
	"map.loading":     {"Preparing the map…", "Preparo la mappa…"},
	"map.slow":        {"Still working: a large memory takes a moment, the first time only.", "Ci vuole ancora un po': una memoria grande richiede un momento, solo la prima volta."},
	"map.fail":        {"The map could not be read.", "Non sono riuscito a leggere la mappa."},
	"map.retry":       {"Try again", "Riprova"},
	"map.nowork":      {"This browser cannot prepare the map. The list below has every page.", "Questo browser non riesce a preparare la mappa. L'elenco qui sotto ha tutte le pagine."},

	"map.search.label": {"Search the map", "Cerca nella mappa"},
	"map.search.hint":  {"Find a page (Enter: search the text too)", "Trova una pagina (Invio: cerca anche nel testo)"},
	"map.search.none":  {"Nothing found", "Non ho trovato niente"},
	"map.search.one":   {"%d page found", "%d pagina trovata"},
	"map.search.other": {"%d pages found", "%d pagine trovate"},
	"map.search.clear": {"Clear the search", "Cancella la ricerca"},

	"map.areas":     {"Areas", "Aree"},
	"map.area.root": {"Top level", "Livello principale"},
	"map.area.all":  {"All areas", "Tutte le aree"},
	"map.area.on":   {"Showing only %s", "Mostro solo %s"},

	"map.zoom.in":  {"Zoom in", "Avvicina"},
	"map.zoom.out": {"Zoom out", "Allontana"},
	"map.zoom.fit": {"Show everything", "Mostra tutto"},

	"map.preview":       {"Page preview", "Anteprima della pagina"},
	"map.preview.open":  {"Open the page", "Apri la pagina"},
	"map.preview.close": {"Close the preview", "Chiudi l'anteprima"},
	"map.preview.links": {"Linked pages", "Pagine collegate"},
	"map.preview.none":  {"This page has no links.", "Questa pagina non ha legami."},
	"map.preview.more":  {"and %d more", "e altre %d"},
	"map.preview.area":  {"Area: %s", "Area: %s"},
	"map.preview.day":   {"Changed %s", "Modificata il %s"},
	"map.selected":      {"%s selected", "%s selezionata"},

	"map.list":       {"The same as a list", "La stessa cosa, in elenco"},
	"map.list.one":   {"%d page", "%d pagina"},
	"map.list.other": {"%d pages", "%d pagine"},
	"map.list.top":   {"Most linked", "Le più collegate"},
	"map.list.all":   {"All the pages of this area", "Tutte le pagine di quest'area"},

	"map.keys": {"/ search · + − zoom · 0 all · arrows between linked pages · Enter open · Esc close", "/ cerca · + − zoom · 0 tutto · frecce tra pagine collegate · Invio apre · Esc chiude"},
}

// mapJSKeys are the words the script needs; the page carries them (the script never has its own text).
var mapJSKeys = []string{
	"map.loading", "map.slow", "map.fail", "map.retry", "map.nowork", "map.canvas",
	"map.search.none", "map.search.one", "map.search.other", "map.search.clear", "map.area.root", "map.area.all", "map.area.on",
	"map.zoom.in", "map.zoom.out", "map.zoom.fit",
	"map.preview.open", "map.preview.close", "map.preview.links", "map.preview.none", "map.preview.more", "map.preview.area", "map.preview.day", "map.selected",
	"map.list.one", "map.list.other", "map.list.top", "map.list.all",
	"map.keys",
}
