package memory

func init() {
	register(&Language{
		Code: "pt", Name: "Portuguese",
		Areas: Areas{"eu", "projetos", "clientes", "pessoas", "notas", "diario", "inbox", "competencias"}, Weeks: "semanas",
		AboutMe:   "Sobre mim",
		NotesHead: "Notas", FromInbox: "do inbox",
		Days:      [7]string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"},
		Months:    [12]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"},
		DateFmt:   "{weekday}, {day} de {month} de {year}",
		DiaryLede: "O que aconteceu em {date}.",
		InboxLede: "Coisas ditas de passagem, para arrumar nas páginas certas e depois tirar daqui.",
		Done:      "concluída", Dropped: "descartada", DonePl: "concluídas", DroppedPl: "descartadas",
		Closed:   "{n} tarefas fechadas: ",
		Inferred: "deduzido",
	})
}
