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
	})
}
