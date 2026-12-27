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
		Common: `il lo la i gli le un uno una di a da in con su per tra fra e ed o ma che chi cosa come dove quando quale quali mi ti ci si me te mio mia
			miei mie suo sua del dello della dei degli delle al allo alla ai agli alle dal dalla nel nella nei nelle sul sulla non ho ha sono dell all nell
			sull dall quell`,
	})
}
