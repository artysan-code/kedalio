package tasks

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CheckTaskPage judges a task page that comes from outside (an export folder) with the task book's own reading: the
// path is tasks/<id>.md, the front matter has an id (the path's) and a title, and a status, when given, is one of the
// five. It returns the reasons the page is refused; none means FromFile reads it as the task the path names.
func CheckTaskPage(path, body string) []string {
	id := TaskIDOf(path)
	if id == "" {
		return []string{"not a task page path: a task page is tasks/t-<id>.md"}
	}
	t := FromFile(body, "")
	if t == nil {
		return []string{"not a task: it needs front matter with an id and a title"}
	}
	var reasons []string
	if t.ID != id {
		reasons = append(reasons, fmt.Sprintf("the id %q is not the one of the path (%s)", t.ID, id))
	}
	// FromFile reads an unknown status as todo; a page that says one is refused instead
	if m := frontOf(body); m != nil {
		for _, line := range strings.Split(m[1], "\n") {
			kv := kvRe.FindStringSubmatch(line)
			if kv == nil || kv[1] != "status" {
				continue
			}
			raw := strings.TrimSpace(kv[2])
			var s string
			if json.Unmarshal([]byte(raw), &s) != nil {
				s = raw
			}
			if !ValidStatus(Status(s)) {
				reasons = append(reasons, fmt.Sprintf("the status %q is not one of %s", s, joinStatuses()))
			}
		}
	}
	return reasons
}

// CheckViewPage judges a saved view that comes from outside as the views code reads it: the path is views/<name>.md
// with a name a view can have, and the page parses as a view query.
func CheckViewPage(path, body string) []string {
	name := strings.TrimSuffix(strings.TrimPrefix(path, "views/"), ".md")
	if !strings.HasPrefix(path, "views/") || !strings.HasSuffix(path, ".md") || !viewNameRe.MatchString(name) {
		return []string{"not a view page path: a view is views/<name>.md with a lower-case name"}
	}
	if _, err := ParseView(name, body); err != nil {
		return []string{err.Error()}
	}
	return nil
}
