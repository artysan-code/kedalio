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
		Common: `o a os as um uma uns umas e ou mas nem que como onde quando qual quais quem quanto quanta quantos quantas por para com sem sobre de do da
			dos das em no na nos nas ao aos num numa pelo pela pelos pelas desde ate entre contra durante eu tu ele ela nos eles elas voce voces me te se lhe lhes
			meu minha meus minhas teu tua seu sua seus suas nosso nossa e sao era eram foi foram ser estar esta estao estava ha tem tenho pode posso deve devo
			nao sim ja ainda tambem muito mais menos este esta estes estas esse essa isso isto aquele porque alguem algo todo toda todos todas`,
	})
}
