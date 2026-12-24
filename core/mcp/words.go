package mcp

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// How the core compares two short texts (a question and a title, a new line and the lines of its page) with no model: by
// the words that say what they are about, each cut to what its endings do not change.

var tokenRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// fillers are the words of any sentence, in the languages of most databases, and what a question asks with.
var fillers = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`the and for that this with from have has had been will would about when where which there their they them then than also because into over only just more most
		very still after before since while was were are not but you your our his her its who how what why did does doing done can could should must need get got any all out off one
		della delle degli dello dalla dalle nella nelle sulla sulle dal del dei nel nei sul sui per con non una uno gli che chi cui come sono anche perche quando dove quale quali quanto questo questa questi
		queste quello quella solo dopo prima ancora essere stato stata hanno fatto fare devo deve devi dobbiamo cosa ogni entro tra fra poi piu
		para como pero esta este esto desde cuando donde porque tambien por los las unos una que pour avec dans mais plus cette sont les des une der die das und den dem ein eine einen nach auch wird sind nicht mit von`) {
		out[w] = true
	}
	return out
}()

// stem is a word without what its endings change: «passaporti» and «passaporto», «mails» and «mail» are one word. It is a
// cut and no grammar, so two words that begin alike can meet; where it matters more than one word must agree.
func stem(w string) string {
	keep := utf8.RuneCountInString(w)
	switch {
	case strings.ContainsFunc(w, unicode.IsDigit):
	case keep >= 7:
		keep = 6
	case keep >= 5:
		keep = 4
	}
	return string([]rune(w)[:keep])
}

// stems are the words of a text that say what it is about. A bare number is a day, an amount, one of a series: it is left
// out, and one with letters («F24») is a name.
func stems(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range tokenRe.FindAllString(fold(text), -1) {
		letters := strings.ContainsFunc(w, unicode.IsLetter)
		if letters && !fillers[w] && (utf8.RuneCountInString(w) > 2 || strings.ContainsFunc(w, unicode.IsDigit)) {
			out[stem(w)] = true
		}
	}
	return out
}
