package memory

import "testing"

func TestTheWebsMarkIsNoWordOfATitle(t *testing.T) {
	if words := TitleWords(WebTag + " Pay the plumber"); words["web"] {
		t.Errorf("%v", words)
	}
}
