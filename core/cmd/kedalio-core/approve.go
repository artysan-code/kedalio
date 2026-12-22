package main

import "os"

// geteuid is a variable so a test can be root.
var geteuid = os.Geteuid

// approveGone is what `kedalio-core approve` answers, in every form: it existed up to 1.13 and whoever asks for it may
// be doing so for a stranger (ADR 0014).
type approveGone struct{}

func (approveGone) Error() string {
	return "Since 1.14 the server gives the code. Nothing was approved. If someone sent you this code, they are trying to get " +
		"in. To connect your own app: open its sign-in page, run `kedalio-core pair` and type the code there."
}

// runApprove reads none of its arguments: -yes, -list and -deny get the same answer as a code.
func runApprove([]string) error { return approveGone{} }
