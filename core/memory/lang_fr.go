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
		Common: `le la les l un une des du de d et ou mais donc car ni que qu qui quoi dont ou quand comment pourquoi quel quelle quels quelles combien
			a au aux en dans par pour sur sous avec sans chez vers entre depuis pendant avant apres contre selon je j tu il elle on nous vous ils elles me m te t se s
			mon ma mes ton ta tes son sa ses notre nos votre vos leur leurs est sont etait etaient etre ai as avons avez ont avait avaient sera
			c ce cet cette ces ca cela ne n pas plus moins tres aussi deja encore y si tout toute tous toutes peut peux doit dois faut fait`,
	})
}
