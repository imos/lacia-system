package self

import (
	"regexp"
	"strings"
)

// An item of the document is one list line. It starts with the day its
// text last changed, as "- [2026-11-24] ...". The server writes that day;
// the model only reads it.
var itemLine = regexp.MustCompile(`^([-*] )(?:\[(\d{4}-\d{2}-\d{2})\] ?)?(.*)$`)

// splitItem takes a list line apart. ok is false for any other line.
func splitItem(line string) (mark, day, body string, ok bool) {
	m := itemLine.FindStringSubmatch(line)
	if m == nil {
		return "", "", "", false
	}
	return m[1], m[2], strings.TrimSpace(m[3]), true
}

// StripDates returns doc without the days at the head of its items. The
// checks of length and of change count the text alone.
func StripDates(doc string) string {
	lines := strings.Split(doc, "\n")
	for i, line := range lines {
		if mark, day, body, ok := splitItem(line); ok && day != "" {
			lines[i] = mark + body
		}
	}
	return strings.Join(lines, "\n")
}

// itemDates maps the text of each dated item to its day. Where the same
// text appears twice, the older day stays.
func itemDates(doc string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(doc, "\n") {
		if _, day, body, ok := splitItem(line); ok && day != "" {
			if old, seen := out[body]; !seen || day < old {
				out[body] = day
			}
		}
	}
	return out
}

// stamp writes a day on every item of doc: the one kept for the same text
// in any of the sources, the older where several know it, and otherwise
// today. Whatever day the text itself carried is dropped, so that the model
// cannot move a day by rewriting it.
func stamp(doc, today string, sources ...string) string {
	known := map[string]string{}
	for _, source := range sources {
		for body, day := range itemDates(source) {
			if old, seen := known[body]; !seen || day < old {
				known[body] = day
			}
		}
	}
	lines := strings.Split(doc, "\n")
	for i, line := range lines {
		mark, _, body, ok := splitItem(line)
		if !ok {
			continue
		}
		day := known[body]
		if day == "" {
			day = today
		}
		lines[i] = mark + "[" + day + "] " + body
	}
	return strings.Join(lines, "\n")
}
