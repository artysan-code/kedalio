package memory

// Two pages of the owner's own, under their own area: what not to keep, and a short profile. Their file names depend on the
// account's language; every language but Italian uses the English ones.

// KeepPage is the owner's page of rules on what the memory must not keep, without «.md». Its front matter `block` lists
// the words that stop a write; its text is the rules in the owner's words, which the assistant reads at the start of a session.
func KeepPage(a Areas) string {
	if a == AreasIT {
		return a.Self + "/cosa-non-tenere"
	}
	return a.Self + "/what-not-to-keep"
}

// PeoplePage is the page that says who uses the account, without «.md», read at a session start only while the `people`
// feature is on: plain words by the owner, e.g. «Alice: chemistry; her pages are under people/alice/». Nothing parses it.
func PeoplePage(a Areas) string {
	if a == AreasIT {
		return a.Self + "/chi-parla"
	}
	return a.Self + "/who-is-speaking"
}

// ProfilePage is the owner's short profile, without «.md»: how they speak, what they aim at, how they like to work.
func ProfilePage(a Areas) string {
	if a == AreasIT {
		return a.Self + "/profilo-breve"
	}
	return a.Self + "/short-profile"
}
