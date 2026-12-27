package memory

func init() {
	register(&Language{
		Code: "de", Name: "German",
		Areas: Areas{"ich", "projekte", "kunden", "personen", "notizen", "tagebuch", "inbox", "kompetenzen"}, Weeks: "wochen",
		AboutMe:   "Über mich",
		NotesHead: "Notizen", FromInbox: "aus der Inbox",
		Days:      [7]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"},
		Months:    [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
		DateFmt:   "{weekday}, {day}. {month} {year}",
		DiaryLede: "Was am {date} passiert ist.",
		InboxLede: "Nebenbei Gesagtes, in die richtigen Seiten einzuordnen und dann hier zu entfernen.",
		Done:      "erledigt", Dropped: "verworfen", DonePl: "erledigt", DroppedPl: "verworfen",
		Closed:   "{n} Aufgaben abgeschlossen: ",
		Inferred: "abgeleitet",
		Common: `der die das den dem des ein eine einen einem einer eines und oder aber doch denn weil wenn als wie wo wohin woher wer wen wem wessen was wann warum
			welche welcher welches welchen welchem ich du er sie es wir ihr mich dich sich uns euch mir dir ihm ihn ihnen mein meine meinen meinem meiner dein deine sein seine
			unser unsere von zu zum zur mit ohne fur gegen bei beim nach vor uber unter auf an am im in ins aus bis durch um seit wahrend zwischen neben hinter
			ist sind war waren bin bist wird werden wurde wurden hat haben habe hatte hatten kann konnen muss mussen soll sollen will wollen darf durfen
			nicht kein keine keinen noch schon auch nur sehr mehr hier da dort dies diese dieser dieses diesen jetzt so man etwas alle alles`,
	})
}
