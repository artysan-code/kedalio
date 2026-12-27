package memory

func init() {
	register(&Language{
		Code: "en", Name: "English",
		Areas: AreasEN, Weeks: "weeks",
		AboutMe:   "About me",
		NotesHead: "Notes", FromInbox: "from inbox",
		Days:      [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		Months:    [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		DateFmt:   "{weekday} {day} {month} {year}",
		DiaryLede: "What happened on {date}.",
		InboxLede: "Things said in passing, to sort into the right pages and then take out of here.",
		Done:      "done", Dropped: "dropped", DonePl: "done", DroppedPl: "dropped",
		Closed:   "closed {n} tasks: ",
		Inferred: "inferred",
		Common:   `the an of to on for and or with my is are what who how where when which about`,
	})
}
