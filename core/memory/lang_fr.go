package memory

func init() {
	register(&Language{
		Code: "fr", Name: "French",
		Areas: Areas{"moi", "projets", "clients", "personnes", "notes", "journal", "inbox", "competences"}, Weeks: "semaines",
		AboutMe:   "À propos de moi",
		NotesHead: "Notes", FromInbox: "depuis l'inbox",
		Days:      [7]string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"},
		Months:    [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
		DateFmt:   "{weekday} {day} {month} {year}",
		DiaryLede: "Ce qui s'est passé le {date}.",
		InboxLede: "Choses dites en passant, à ranger dans les bonnes pages puis à retirer d'ici.",
		Done:      "faite", Dropped: "abandonnée", DonePl: "faites", DroppedPl: "abandonnées",
		Closed:   "{n} tâches clôturées : ",
		Inferred: "déduit",
	})
}
