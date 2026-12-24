package mcp

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A secret has a shape the mask and vault.SecretPairs know (a token, `name = value`) until a person says it: «the alarm code is 4471», «la
// password del wifi è …». An assistant asked to remember one keeps it, whatever it was told about secrets, so the refusal
// is here. It judges words, so it can be wrong both ways: a sentence that says where a password is kept, or how long it
// has to be, must pass, and a refusal says how to put it.

// passphraseWords is how many words a password made of words has at most.
const passphraseWords = 5

const spokenWhy = "it says a password or a code in words: never in the memory; say where it is kept instead (a password manager, the service's panel)"

var (
	// the names of a secret, and of a code that is one only when it opens something, in the languages a database can have
	secretNoun = `pass(?:word|wd|phrase|code)|parola d['’]ordine|contraseña|mot de passe|passwort|kennwort|senha|palavra-passe`
	codeNoun   = `pin|puk|cvv|code|codice|código|combination|combinazione|combinación|combinação|combinaison|kombination`
	pinNoun    = regexp.MustCompile(`(?i)^(pin|puk|cvv)$`)
	opens      = regexp.MustCompile(`(?i)(^|[^\p{L}])(alarm[ea]?|allarme|safe|cassaforte|cofre|coffre|tresor|doors?|port[ae]|portone|puerta|tür|gate|cancello|garage|access|accesso|acceso|accès|unlock|sblocco|security|card|carta|bancomat|tarjeta|cartão|sim|phone|telefono|cancelli)([^\p{L}]|$)`)
	spoken     = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_])(?:(` + secretNoun + `)|(` + codeNoun + `))((?:\s[^:=\n]{0,40}?)?)(\s*:\s*|\s+(?:is|è|es|est|ist|é)\s+)(["“«'‘]?)([^\s"”»]+)((?:\s+[^\s]+)?)`)
	clauseEnd  = regexp.MustCompile(`[.;!?]\s+|\n`)
	// what is said about a secret and not of it: a password manager, the rules of a password, its page
	aboutIt = regexp.MustCompile(`(?i)^\s+(manager|rules?|polic(y|ies)|reset|pages?|fields?|forms?|length|hints?|change|check|hash\p{L}*|strength|generator)([^\p{L}]|$)`)
	ofIt    = regexp.MustCompile(`(?i)(gestor[ei]?|gestionnaire|manager|regol[ae]|règles?|reglas?|regras?|lunghezza|campo|pagina|cambio)\s+(\p{L}+['’]?\s*){0,2}$`)
	// a value that names where or how a secret is: a variable, a password manager, a length, a hash, a day, a size
	namesIt = regexp.MustCompile("(?i)^[$<(/~`{\\[]|password$|^keepass|^\\d+[- ]?\\p{L}+$|^(sha|utf|aes|md|base)\\W?\\d|^\\d{4}-\\d{2}-\\d{2}$|^\\d{1,2}[/.]\\d{1,2}([/.]\\d{2,4})?$|^\\d+x\\d+$")
	// a word that says since when and not what: the value, if there is one, comes after it
	sinceWhen = regexp.MustCompile(`(?i)^(now|still|always|again|currently|just|only|ora|adesso|sempre|ancora|attualmente|solo|ahora|siempre|todavía|toujours|maintenant|encore|jetzt|immer|noch|agora|sempre|ainda)$`)
	// a word that begins where a secret is kept, who has it or how it is, not the secret
	notTheValue = regexp.MustCompile(`(?i)^(in|on|at|inside|under|with|from|by|see|ask|kept|stored|saved|held|written|shared|managed|set|changed|rotated|expired|required|needed|missing|wrong|weak|strong|old|new|safe|secret|the|an?|not|never|always|still|now|only|too|very|valid|different|same|long|short|made|` +
		`nel(l[aeo]?|l['’].*)?|nei|negli|sul(l[aeo]?|l['’].*)?|su|dentro|presso|da(l|lla)?|vedi|chied\p{L}*|salvat[ao]|custodit[ao]|conservat[ao]|scritt[ao]|cambiat[ao]|scadut[ao]|sbagliat[ao]|debole|forte|vecchi[ao]|nuov[ao]|obbligatori[ao]|sempre|mai|non|ancora|lung[ao]|cort[ao]|compost[ao]|ugual[ei]|stess[ao]|solo|troppo|il|l[aeo]|un[ao]?|l['’].*|` +
		`en|dentro|junto|guardada|cambiada|siempre|nunca|no|el|los|las|dans|chez|auprès|voir|gardé|changé|toujours|jamais|les?|une?|im|bei|siehe|gespeichert|geändert|immer|nie|nicht|de[rmn]|das|die|ein|na|num|numa|com|ver|guardada|sempre|não|o|os|as|um|uma)$`)
)

// spokenSecret reports whether a text says a secret in words.
func spokenSecret(text string) bool {
	for _, clause := range clauseEnd.Split(text, -1) {
		for _, at := range spoken.FindAllStringSubmatchIndex(clause, -1) {
			part := func(i int) string {
				if at[2*i] < 0 {
					return ""
				}
				return clause[at[2*i]:at[2*i+1]]
			}
			before, between, link, quote, value, more := clause[:at[3]], part(4), part(5), part(6), strings.Trim(part(7), `.,;:!?)'’`), strings.TrimSpace(part(8))
			// «is now Tr0ub4dor»: past the word that says since when, only a value with figures counts, since plain words there
			// are mostly about the secret («is now much stronger»)
			later := false
			if ws := strings.Fields(clause[at[14]:]); len(ws) > 1 && sinceWhen.MatchString(ws[0]) {
				later, value = true, strings.Trim(ws[1], `"“«‘”»'.,;:!?)`)
			}
			// a code opens something, or is a PIN and nothing else is said of it («the project's pin» is not one)
			lone := pinNoun.MatchString(part(3)) && strings.TrimSpace(between) == ""
			if part(3) != "" && !lone && !opens.MatchString(before+" "+between) || namesIt.MatchString(part(7)) || namesIt.MatchString(value) || aboutIt.MatchString(between) || ofIt.MatchString(before) || notTheValue.MatchString(value) {
				continue
			}
			// a password in plain words is short; more words than a passphrase has are a sentence about it
			sentence := len(strings.Fields(clause[at[14]:])) > passphraseWords
			digits, plain := 0, true
			for _, r := range value {
				if unicode.IsDigit(r) {
					digits++
				}
				plain = plain && unicode.IsLetter(r)
			}
			switch {
			case part(3) != "":
				// a code is figures; in plain letters it is a word about it
				if digits >= 3 {
					return true
				}
			case digits > 0 && utf8.RuneCountInString(value) >= 4:
				return true
			case sentence || !plain || later:
			case digits == 0 && value != "" && (strings.Contains(link, ":") || quote != ""):
				return true
			case digits == 0 && more != "" && !notTheValue.MatchString(strings.Trim(more, `.,;:!?)`)):
				return true
			}
		}
	}
	return false
}

// newSpokenSecret is spokenSecret of the lines a write brings: a page that says one from before stays editable.
func newSpokenSecret(was, body string) bool {
	old := map[string]bool{}
	for _, l := range strings.Split(was, "\n") {
		old[l] = true
	}
	for _, l := range strings.Split(body, "\n") {
		if !old[l] && spokenSecret(l) {
			return true
		}
	}
	return false
}
