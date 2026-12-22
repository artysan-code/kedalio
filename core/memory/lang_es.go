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
	})
}
