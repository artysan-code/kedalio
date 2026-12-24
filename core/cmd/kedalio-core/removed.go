package main

// removed names the commands a release had and a later one took out, with what to use instead.
var removed = map[string]string{
	"ui":     "`ui` was removed after 1.9.0; " + readInstead,
	"browse": "`browse` was removed after 1.14.0; " + readInstead,
	"skills": "`skills export` was removed after 1.14.0; the skills are pages like the others: `kedalio-core export -out <folder>` writes them too",
}

const readInstead = "read your memory through your assistant, or as Markdown files with `kedalio-core export -out <folder>`"

// removedCommand says whether name is a command that was taken out, and the line that tells the owner so.
func removedCommand(name string) (string, bool) {
	msg, ok := removed[name]
	return msg, ok
}
