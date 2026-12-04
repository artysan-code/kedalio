// Package feed renders the owner's open tasks with a due day as an iCalendar (RFC 5545) feed a calendar app can
// subscribe to. The feed leaves the owner's server for a third party's (the calendar provider), so what it says is a
// fixed, small set: a task's id, its due day and time and, only when the token asks for it, its title. Never notes,
// people, projects or links.
package feed

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Detail is how much of a task the feed tells.
type Detail string

const (
	// Private tells «Task due» and nothing else about the task.
	Private Detail = "private"
	// Titles adds the task's title.
	Titles Detail = "titles"
)

// ValidDetail is whether d is one of the two.
func ValidDetail(d Detail) bool { return d == Private || d == Titles }

// Item is a task as the feed sees it.
type Item struct {
	ID, Title string
	Due       string // YYYY-MM-DD
	Time      string // HH:MM, in the owner's zone; empty for a whole day
}

// Window is the days the feed covers: from 14 days ago to 365 days ahead of today in zone, as YYYY-MM-DD.
func Window(now time.Time, zone *time.Location) (from, to string) {
	d := now.In(zone)
	return d.AddDate(0, 0, -14).Format(time.DateOnly), d.AddDate(0, 0, 365).Format(time.DateOnly)
}

// maxTitle keeps a pathological title from making a huge feed.
const maxTitle = 500

// Render is the feed for items. DTSTAMP is midnight UTC of today, not the time of the request, so the same tasks give
// the same bytes all day and the ETag can say «unchanged». An item whose day does not parse, or whose id leaves no UID, is left out.
func Render(items []Item, detail Detail, now time.Time, zone *time.Location) []byte {
	var b strings.Builder
	line := func(s string) { fold(&b, s) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Kedalio//Task due//EN")
	line("CALSCALE:GREGORIAN")
	stamp := now.UTC().Format("20060102") + "T000000Z"
	for _, it := range items {
		day, err := time.ParseInLocation(time.DateOnly, it.Due, zone)
		id := uid(it.ID)
		if err != nil || id == "" {
			continue
		}
		start := "DTSTART;VALUE=DATE:" + day.Format("20060102")
		if at, err := time.ParseInLocation("2006-01-02 15:04", it.Due+" "+it.Time, zone); it.Time != "" && err == nil {
			start = "DTSTART:" + at.UTC().Format("20060102T150405Z")
		}
		summary := "Task due"
		if detail == Titles {
			summary = escape(it.Title)
		}
		line("BEGIN:VEVENT")
		line("UID:" + id + "@kedalio")
		line("DTSTAMP:" + stamp)
		line(start)
		line("SUMMARY:" + summary)
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return []byte(b.String())
}

// uid keeps the characters a UID can safely carry.
func uid(id string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			return r
		}
		return -1
	}, id)
}

// escape makes s an iCalendar TEXT value: backslash, semicolon and comma are escaped, every kind of line break becomes
// the two characters \n, and any other control character is dropped, so a title can never start a line of its own.
func escape(s string) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	n := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		if n++; n > maxTitle {
			break
		}
		switch {
		case r == '\r':
			if i < len(s) && s[i] == '\n' {
				i++
			}
			b.WriteString(`\n`)
		case r == '\n', r == 0x85, r == 0x2028, r == 0x2029:
			b.WriteString(`\n`)
		case r < 0x20, r >= 0x7f && r <= 0x9f:
			// dropped
		case r == '\\', r == ';', r == ',':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fold writes s as lines of at most 75 octets ending in CRLF; a continuation starts with one space. It never cuts a
// character in two.
func fold(b *strings.Builder, s string) {
	limit := 75
	for len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n ")
		s = s[cut:]
		limit = 74
	}
	b.WriteString(s)
	b.WriteString("\r\n")
}
