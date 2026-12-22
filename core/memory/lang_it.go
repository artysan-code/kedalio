package memory

func init() {
	register(&Language{
		Code: "it", Name: "Italian",
		Areas: AreasIT, Weeks: "settimane",
		AboutMe:   "Chi sono",
		NotesHead: "Note", FromInbox: "dall'inbox",
		Days:      [7]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"},
		Months:    [12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
		DateFmt:   "{weekday} {day} {month} {year}",
		DiaryLede: "Cosa è successo il {date}.",
		InboxLede: "Cose dette al volo, da sistemare nelle pagine giuste e poi togliere da qui.",
		Done:      "completata", Dropped: "lasciata cadere", DonePl: "completate", DroppedPl: "lasciate cadere",
		Closed:   "chiuse {n} task: ",
		Inferred: "dedotto",
	})
}
