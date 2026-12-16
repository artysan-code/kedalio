package ui

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The page speaks the language of the database it reads: English and Italian are complete, any other language shows
// English until a catalogue is added (one more column in cat).

// loc is a language for one request: its words, its dates, and "now" (a field so a test can fix it).
type loc struct {
	code string // "en" or "it"
	now  time.Time
	zone *time.Location
}

// Code is the language's code, for the lang attribute.
func (l *loc) Code() string { return l.code }

func newLoc(code string, now time.Time) *loc {
	if code != "it" {
		code = "en"
	}
	return &loc{code: code, now: now, zone: time.Local}
}

var instructionLanguage = regexp.MustCompile(`Answer in ([A-Za-z]+)`)

// languageOf reads the language a core says its owner's memory is in (its instructions end «Answer in Italian.»).
func languageOf(instructions string) string {
	m := instructionLanguage.FindStringSubmatch(instructions)
	if m == nil {
		return "en"
	}
	switch strings.ToLower(m[1]) {
	case "italian", "italiano":
		return "it"
	}
	return "en"
}

// codeOf maps a flag or an environment value («it», «it_IT.UTF-8», «italian») to a language code, or "".
func codeOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(s, "it"):
		return "it"
	case strings.HasPrefix(s, "en"):
		return "en"
	}
	return ""
}

// T is the words of key in this language; the arguments fill its %s and %d.
func (l *loc) T(key string, args ...any) string {
	w, ok := cat[key]
	if !ok {
		return key
	}
	s := w[0]
	if l.code == "it" && w[1] != "" {
		s = w[1]
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// N is key.one or key.other by the count n, with n as its first argument.
func (l *loc) N(key string, n int, args ...any) string {
	k := key + ".other"
	if n == 1 {
		k = key + ".one"
	}
	return l.T(k, append([]any{n}, args...)...)
}

var months = [2][12]string{
	{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
}

// Date is a day as people say it: «16 dicembre», «16 December», with the year when it is not this year. iso is
// YYYY-MM-DD or a longer stamp; what cannot be read is shown as it came.
func (l *loc) Date(iso string) string {
	if len(iso) < 10 {
		return iso
	}
	t, err := time.Parse("2006-01-02", iso[:10])
	if err != nil {
		return iso
	}
	return l.dayOf(t)
}

func (l *loc) dayOf(t time.Time) string {
	i := 0
	if l.code == "it" {
		i = 1
	}
	m := months[i][t.Month()-1]
	var s string
	if l.code == "it" {
		s = fmt.Sprintf("%d %s", t.Day(), m)
	} else {
		s = fmt.Sprintf("%d %s", t.Day(), m)
	}
	if t.Year() != l.now.In(l.zone).Year() {
		s += fmt.Sprintf(" %d", t.Year())
	}
	return s
}

// Stamp is an RFC 3339 time as a day, in the computer's own zone.
func (l *loc) Stamp(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return l.Date(at)
	}
	return l.dayOf(t.In(l.zone))
}

// Ago is how long before now a time was: «adesso», «2 minuti fa», «oggi alle 14:03», «ieri alle 09:10».
func (l *loc) Ago(t time.Time) string {
	d := l.now.Sub(t)
	local := t.In(l.zone)
	switch {
	case d < 45*time.Second:
		return l.T("ago.now")
	case d < time.Hour:
		return l.N("ago.min", max(1, int(d.Minutes()+.5)))
	}
	hm := local.Format("15:04")
	ny, nm, nd := l.now.In(l.zone).Date()
	ty, tm, td := local.Date()
	switch {
	case ny == ty && nm == tm && nd == td:
		return l.T("ago.today", hm)
	case l.now.In(l.zone).AddDate(0, 0, -1).Format("2006-01-02") == local.Format("2006-01-02"):
		return l.T("ago.yesterday", hm)
	}
	return l.T("ago.day", l.dayOf(local), hm)
}

// DayHeading is the title of a day in the activity: «Oggi», «Ieri», «15 dicembre».
func (l *loc) DayHeading(t time.Time) string {
	local := t.In(l.zone)
	switch now := l.now.In(l.zone); {
	case local.Format("2006-01-02") == now.Format("2006-01-02"):
		return l.T("day.today")
	case local.Format("2006-01-02") == now.AddDate(0, 0, -1).Format("2006-01-02"):
		return l.T("day.yesterday")
	}
	return l.dayOf(local)
}

// cat is every word the page says: key → {English, Italian}.
var cat = map[string][2]string{
	"skip":                 {"Skip to the content", "Vai al contenuto"},
	"screens":              {"Screens", "Schermate"},
	"where.readonly":       {"Read only · %s", "Sola lettura · %s"},
	"where.local":          {"this computer", "questo computer"},
	"where.server":         {"a server", "un server"},
	"nav.pages":            {"Pages", "Pagine"},
	"nav.due":              {"To check", "Da ricontrollare"},
	"nav.unanswered":       {"Unanswered", "Senza risposta"},
	"nav.activity":         {"Activity", "Attività"},
	"t.home":               {"Pages", "Pagine"},
	"t.pages":              {"Pages", "Pagine"},
	"t.map":                {"Map", "Mappa"},
	"nav.map":              {"Map", "Mappa"},
	"search.cue":           {"Search", "Cerca"},
	"sort.label":           {"Order the pages", "Ordina le pagine"},
	"sort.recent":          {"Most recent", "Più recenti"},
	"sort.degree":          {"Most linked", "Più collegate"},
	"sort.area":            {"By area", "Per area"},
	"sort.due":             {"To check again", "Da ricontrollare"},
	"sort.degree.old":      {"“Most linked” needs a newer core.", "«Più collegate» chiede un core più recente."},
	"sort.degree.full":     {"“Most linked” is for a sign-in with full access.", "«Più collegate» si vede con un accesso completo."},
	"sort.degree.part":     {"“Most linked” is not shown: the memory is larger than what is read.", "«Più collegate» non si mostra: la memoria è più grande di quanto si legge."},
	"sort.degree.na":       {"“Most linked” could not be read now.", "«Più collegate» ora non si riesce a leggere."},
	"sort.due.old":         {"“To check again” needs a newer core.", "«Da ricontrollare» chiede un core più recente."},
	"sort.due.na":          {"“To check again” could not be read now.", "«Da ricontrollare» ora non si riesce a leggere."},
	"sort.expired":         {"Past their date", "Scadute"},
	"sort.long":            {"Not checked for long", "Da tempo"},
	"sort.rest":            {"The rest", "Il resto"},
	"sort.noarea":          {"No area", "Senza area"},
	"pages.count.one":      {"%d page", "%d pagina"},
	"pages.count.other":    {"%d pages", "%d pagine"},
	"pages.links.one":      {"%d link", "%d legame"},
	"pages.links.other":    {"%d links", "%d legami"},
	"pages.more":           {"The newest %d are listed.", "Sono elencate le %d più recenti."},
	"state.pages.empty":    {"There are no pages yet. What an assistant writes will be listed here.", "Non ci sono ancora pagine. Quello che scrive un assistente comparirà qui."},
	"t.search":             {"Search", "Cerca"},
	"t.neighbors":          {"Neighbours of %s", "Vicini di %s"},
	"t.page":               {"Page", "Pagina"},
	"t.due":                {"To check again", "Da ricontrollare"},
	"t.unanswered":         {"Questions without an answer", "Domande senza risposta"},
	"t.activity":           {"Activity", "Attività"},
	"search.label":         {"Search the memory", "Cerca nella memoria"},
	"search.button":        {"Search", "Cerca"},
	"search.hits.one":      {"%d hit for “%s”", "%d risultato per «%s»"},
	"search.hits.other":    {"%d hits for “%s”", "%d risultati per «%s»"},
	"hit.document":         {"A document of %s: read it through the connector", "Un documento di %s: si legge dal connettore"},
	"hit.collection":       {"a collection", "una raccolta"},
	"home.recent":          {"Changed recently", "Cambiato di recente"},
	"home.due":             {"To check again", "Da ricontrollare"},
	"home.unanswered":      {"I could not answer", "Non sapevo rispondere"},
	"home.all":             {"See all", "Vedi tutto"},
	"home.due.none":        {"Nothing is waiting to be checked.", "Niente aspetta di essere ricontrollato."},
	"home.un.none":         {"Every question found an answer.", "Ogni domanda ha trovato risposta."},
	"home.due.more.one":    {"…and %d more", "…e altra %d"},
	"home.due.more.other":  {"…and %d more", "…e altre %d"},
	"home.un.na":           {"The questions without an answer are for a sign-in with full access.", "Le domande senza risposta si vedono con un accesso completo."},
	"page.neighbors":       {"Neighbours", "Vicini"},
	"page.updated":         {"Updated %s", "Aggiornata il %s"},
	"page.by":              {"Written by %s", "Scritta da %s"},
	"page.until":           {"Holds until %s", "Vale fino al %s"},
	"page.checked":         {"Checked %s", "Controllata il %s"},
	"page.from":            {"From %s", "Da %s"},
	"page.details":         {"Details", "Dettagli"},
	"page.rev":             {"Revision", "Revisione"},
	"page.kind":            {"Kind", "Tipo"},
	"page.path":            {"Path", "Percorso"},
	"page.last":            {"Last change", "Ultima modifica"},
	"page.front":           {"Front matter", "Intestazione della pagina"},
	"page.empty":           {"This page has no text.", "Questa pagina non ha testo."},
	"page.root":            {"Pages", "Pagine"},
	"why.short":            {"Written by %s · %s", "Scritto da %s · %s"},
	"why.older":            {"before %s", "prima del %s"},
	"why.title":            {"Who wrote what", "Chi ha scritto cosa"},
	"why.line":             {"Written by %s on %s · revision %d", "Scritto da %s il %s · revisione %d"},
	"why.unknown":          {"Older than what is kept: unknown before %s", "Più vecchio di quello che si conserva: non si sa prima del %s"},
	"why.lines.one":        {"%d line", "%d riga"},
	"why.lines.other":      {"%d lines", "%d righe"},
	"why.from":             {"from %s", "da %s"},
	"why.cut":              {"The page is longer than what is shown here.", "La pagina è più lunga di quanto si vede qui."},
	"who.you":              {"you", "te"},
	"who.page":             {"this page", "questa pagina"},
	"who.upkeep":           {"the nightly tidy-up", "il riordino notturno"},
	"who.unknown":          {"someone", "qualcuno"},
	"nb.out":               {"Links to", "Collega a"},
	"nb.back":              {"Linked from", "È collegata da"},
	"nb.related":           {"Related", "Correlate"},
	"nb.none":              {"None.", "Nessuna."},
	"nb.nosuch":            {"no such page", "pagina che non esiste"},
	"nb.list":              {"As a list", "In elenco"},
	"nb.graph":             {"Graph of the neighbours of %s", "Grafo dei vicini di %s"},
	"nb.move":              {"Move here: %s", "Vai qui: %s"},
	"nb.open":              {"Open the page", "Apri la pagina"},
	"nb.data":              {"As data", "Come dati"},
	"nb.more":              {"and %d more in the list", "e altre %d nell'elenco"},
	"nb.to":                {"links to", "collega a"},
	"nb.from":              {"links here", "collega qui"},
	"nb.rel":               {"related", "correlata"},
	"nb.left":              {"Left out of the lists:", "Non mostrate nelle liste:"},
	"due.past":             {"Past their date", "Scadute"},
	"due.long":             {"Not checked for long", "Non controllate da tempo"},
	"due.chip":             {"Past its date, %s", "Scaduta il %s"},
	"due.checked":          {"checked %s", "controllata il %s"},
	"due.never":            {"never checked", "mai controllata"},
	"due.days":             {"%d days ago", "%d giorni fa"},
	"due.from":             {"from %s", "da %s"},
	"due.none":             {"None.", "Nessuna."},
	"un.asked.one":         {"Asked %d time · last on %s", "Chiesta %d volta · l'ultima il %s"},
	"un.asked.other":       {"Asked %d times · last on %s", "Chiesta %d volte · l'ultima il %s"},
	"act.first":            {"Newest first", "Prima le più recenti"},
	"act.live":             {"Live", "In diretta"},
	"act.offline":          {"The page's server does not answer", "Il server della pagina non risponde"},
	"act.details":          {"Details", "Dettagli"},
	"act.times.one":        {"once", "una volta"},
	"act.times.other":      {"%d times", "%d volte"},
	"act.at":               {"Time", "Ora"},
	"act.tool":             {"Tool", "Strumento"},
	"act.ms":               {"Took %d ms", "Ci ha messo %d ms"},
	"act.stamp":            {"At %s", "Alle %s"},
	"act.tail":             {"the page's own polling is left out", "il controllo che fa questa pagina da sola non è elencato"},
	"day.today":            {"Today", "Oggi"},
	"day.yesterday":        {"Yesterday", "Ieri"},
	"ago.now":              {"now", "adesso"},
	"ago.min.one":          {"%d minute ago", "%d minuto fa"},
	"ago.min.other":        {"%d minutes ago", "%d minuti fa"},
	"ago.today":            {"today at %s", "oggi alle %s"},
	"ago.yesterday":        {"yesterday at %s", "ieri alle %s"},
	"ago.day":              {"%s at %s", "%s alle %s"},
	"state.connecting":     {"Connecting…", "Mi collego…"},
	"state.signing":        {"Waiting for you to sign in, in the window that opened.", "Aspetto che tu acceda, nella finestra che si è aperta."},
	"state.needsignin":     {"The sign-in ended. Sign in again to go on.", "L'accesso è finito. Accedi di nuovo per continuare."},
	"state.failed":         {"Could not connect: %s", "Non riesco a collegarmi: %s"},
	"state.slow":           {"The core did not answer in time. Reload to try again.", "Il server non ha risposto in tempo. Ricarica per riprovare."},
	"state.tooold":         {"This core is too old for this screen (it needs Kedalio 1.8.0 or later).", "Questa versione di Kedalio è troppo vecchia per questa schermata (serve la 1.8.0 o una più recente)."},
	"state.needsfull":      {"This screen is the owner's own reading of the log: it needs a sign-in with full access.", "Questa schermata è la lettura del registro, riservata al proprietario: serve un accesso completo."},
	"state.notfound":       {"There is no such page.", "Questa pagina non esiste."},
	"state.unknown":        {"unknown error", "errore sconosciuto"},
	"state.search.type":    {"Type a few words to search.", "Scrivi qualche parola da cercare."},
	"state.search.none":    {"Nothing found. The question is kept in the list of questions without an answer.", "Non ho trovato niente. La domanda resta tra quelle senza risposta."},
	"state.home.empty":     {"The memory holds no pages here yet.", "Qui la memoria non ha ancora pagine."},
	"state.nb.empty":       {"This page has no links in or out.", "Questa pagina non ha collegamenti."},
	"state.due.empty":      {"Nothing is past its date or waiting to be checked.", "Niente è scaduto o aspetta di essere ricontrollato."},
	"state.un.empty":       {"No question is waiting for an answer.", "Nessuna domanda aspetta una risposta."},
	"state.act.empty":      {"Nothing has been read or written yet.", "Ancora niente è stato letto o scritto."},
	"state.page.noauthors": {"No line has a recorded author.", "Nessuna riga ha un autore registrato."},
	"state.authors.old":    {"This core is too old to say who wrote each line.", "Questa versione di Kedalio è troppo vecchia per dire chi ha scritto ogni riga."},
	"chip.slow":            {"Too slow", "Troppo lenta"},
	"chip.tooold":          {"Needs a newer Kedalio", "Serve un Kedalio più nuovo"},
	"chip.needsfull":       {"Needs full access", "Serve l'accesso completo"},
	"chip.connecting":      {"Connecting", "Collegamento"},
	"chip.waiting":         {"Waiting for you", "Aspetto te"},
	"chip.na":              {"Not available", "Non disponibile"},
	"btn.signin":           {"Sign in", "Accedi"},
	"btn.retry":            {"Try again", "Riprova"},
	"btn.reload":           {"Reload", "Ricarica"},
	"btn.back":             {"Back to the pages", "Torna alle pagine"},
	"signin.window":        {"If no window opened, open the sign-in page.", "Se non si è aperta nessuna finestra, apri la pagina di accesso."},
	"signin.code":          {"The sign-in page must say Kedalio page %s. If it says another name, do not approve it.", "La pagina di accesso deve dire Kedalio page %s. Se dice un altro nome, non approvare."},
	"signin.open":          {"Open the sign-in page", "Apri la pagina di accesso"},
	"err.query":            {"A search is 1 to %d characters.", "Una ricerca è lunga da 1 a %d caratteri."},
}
