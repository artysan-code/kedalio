package ui

// The words that are left of the Map's own screen, English and Italian, added to the page's catalogue (i18n.go is not
// edited for them). The Map is part of the shell now (shell_words.go); these are the area and list words both use.

func init() {
	for k, v := range mapWords {
		cat[k] = v
	}
}

var mapWords = map[string][2]string{
	"map.area.root":  {"Top level", "Livello principale"},
	"map.nolinks":    {"No page links to another yet, so the points are only grouped by area.", "Nessuna pagina ne collega un'altra: i punti sono solo raggruppati per area."},
	"map.list.one":   {"%d page", "%d pagina"},
	"map.list.other": {"%d pages", "%d pagine"},
}
