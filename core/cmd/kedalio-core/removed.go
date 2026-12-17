package main

// removed names the commands a release had and a later one took out, with what to use instead.
var removed = map[string]string{
	"ui": "`ui` was removed after 1.9.0; read your memory with `kedalio-core browse` or through your assistant",
}

// removedCommand says whether name is a command that was taken out, and the line that tells the owner so.
func removedCommand(name string) (string, bool) {
	msg, ok := removed[name]
	return msg, ok
}
