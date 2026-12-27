package memory

func init() {
	register(&Language{
		Code: "es", Name: "Spanish",
		Areas: Areas{"yo", "proyectos", "clientes", "personas", "notas", "diario", "inbox", "competencias"}, Weeks: "semanas",
		AboutMe:   "Sobre mí",
		NotesHead: "Notas", FromInbox: "desde el inbox",
		Days:      [7]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"},
		Months:    [12]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"},
		DateFmt:   "{weekday} {day} de {month} de {year}",
		DiaryLede: "Lo que pasó el {date}.",
		InboxLede: "Cosas dichas de pasada, para ordenar en las páginas correctas y luego quitar de aquí.",
		Done:      "hecha", Dropped: "descartada", DonePl: "hechas", DroppedPl: "descartadas",
		Closed:   "{n} tareas cerradas: ",
		Inferred: "deducido",
		Common: `el la los las lo un una unos unas y e o u ni que como donde cuando cual cuales quien quienes cuanto cuanta cuantos cuantas por para con sin
			sobre de del al en a desde hasta entre hacia segun contra durante yo tu el ella nosotros ellos ellas usted ustedes me te se nos les le mi mis tus su sus
			nuestro nuestra es son era eran fue fueron ser estar esta estan estaba hay ha han he hemos habia tiene tienen puede puedo debe debo
			no si ya aun tambien muy mas menos este estos estas ese esa esos esas aquel esto eso porque pero alguien algo todo toda todos todas`,
	})
}
