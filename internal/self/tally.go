package self

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// An item may end with how often she has seen the same thing: the day she
// first saw it and on how many days, as "（11月20日から、6日）". Words such
// as "for some days" said nothing a reader could check, and grew vaguer each
// time an item was summed up. The rewrite writes the count; the server keeps
// it from going down. The count is not part of the text the lengths and the
// sentences are counted on, like the day at the head of the item.
var tallyMark = regexp.MustCompile(`（(\d{1,2})月(\d{1,2})日から、(\d+)日）$`)

// tally is the count at the end of an item.
type tally struct {
	first time.Time // the day she first saw it
	days  int       // on how many days she has seen it
}

func (t tally) String() string {
	return fmt.Sprintf("（%d月%d日から、%d日）", int(t.first.Month()), t.first.Day(), t.days)
}

// splitTally takes the count off the end of the text of an item. The year
// is the latest that does not put the day after today. ok is false where
// the text has no count.
func splitTally(body string, today time.Time) (text string, t tally, ok bool) {
	m := tallyMark.FindStringSubmatchIndex(body)
	if m == nil {
		return body, tally{}, false
	}
	month, _ := strconv.Atoi(body[m[2]:m[3]])
	day, _ := strconv.Atoi(body[m[4]:m[5]])
	days, _ := strconv.Atoi(body[m[6]:m[7]])
	first := time.Date(today.Year(), time.Month(month), day, 0, 0, 0, 0, today.Location())
	if first.Month() != time.Month(month) || first.Day() != day || days < 1 {
		return body, tally{}, false
	}
	if first.After(today) {
		first = first.AddDate(-1, 0, 0)
	}
	return strings.TrimSpace(body[:m[0]]), tally{first, days}, true
}

// untallied returns the text of an item without its count.
func untallied(body string) string {
	text, _, _ := splitTally(body, time.Now())
	return text
}

// keepTally puts the count of an item on a text made from it, in place of
// any count the model wrote there.
func keepTally(text string, from ...string) string {
	text = untallied(text)
	if t, ok := mergedTally(from); ok {
		return text + t.String()
	}
	return text
}

// withoutTallies returns doc without the counts at the end of its items.
func withoutTallies(doc string) string {
	lines := strings.Split(doc, "\n")
	for i, line := range lines {
		if mark, day, body, ok := splitItem(line); ok {
			if text := untallied(body); text != body {
				if day != "" {
					mark += "[" + day + "] "
				}
				lines[i] = mark + text
			}
		}
	}
	return strings.Join(lines, "\n")
}

// plain returns what the lengths and the sentences are counted on: the
// document without the days at the head of its items and the counts at
// their end.
func plain(doc string) string { return StripDates(withoutTallies(doc)) }

// checkTallies refuses a result that drops or lowers a count the previous
// version had on the same text. The rewrite writes the counts; the server
// only keeps them from going backwards.
func checkTallies(next string, today time.Time, previous string) error {
	known := map[string]tally{}
	for _, line := range strings.Split(previous, "\n") {
		if _, _, body, ok := splitItem(line); ok {
			if text, t, has := splitTally(body, today); has {
				known[text] = t
			}
		}
	}
	var problems []string
	for _, line := range strings.Split(next, "\n") {
		_, _, body, ok := splitItem(line)
		if !ok {
			continue
		}
		text, t, has := splitTally(body, today)
		before, seen := known[text]
		switch {
		case !seen:
		case !has:
			problems = append(problems, fmt.Sprintf("「%s」の末尾の%sが消えています", clip(text, 30), before))
		case t.days < before.days:
			problems = append(problems, fmt.Sprintf("「%s」の日数が、%sから%d日に減っています。日数は減らさないでください", clip(text, 30), before, t.days))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("項目の末尾の日数が、決まりに合いません。%s", strings.Join(problems, "。")+"。")
}

// mergedTally is the count an item made of several keeps: the earliest first
// day and the highest count among them, so that it says no more than one of
// them said. ok is false when none of them had a count.
func mergedTally(bodies []string) (tally, bool) {
	var out tally
	found := false
	for _, body := range bodies {
		_, t, ok := splitTally(body, time.Now())
		if !ok {
			continue
		}
		if !found || t.first.Before(out.first) {
			out.first = t.first
		}
		out.days, found = max(out.days, t.days), true
	}
	return out, found
}

// sameItem is how much of the shorter of two texts its pairs of characters
// must share with the longer for the two to be taken as one item rewritten
// a little. Short texts share their endings, such as 「です。」, with any
// other: they must share sameItemPairs pairs as well.
const (
	sameItem      = 0.6
	sameItemPairs = 20
)

// pairs returns the pairs of characters of a text.
func pairs(s string) map[string]bool {
	r := []rune(s)
	out := map[string]bool{}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

func overlap(a, b map[string]bool) float64 {
	n := 0
	for p := range a {
		if b[p] {
			n++
		}
	}
	if n < sameItemPairs {
		return 0
	}
	return float64(n) / float64(min(len(a), len(b)))
}

// carryTallies gives the items of the shared part the other profile sent the
// counts the same items have in core, the shared part here. The other side
// does not count them, and the rewrite and the shortening must see the same
// item with the same count on both sides. An item is the same where its text
// is, or where it shares sameItem of its pairs of characters.
func carryTallies(peer, core string) string {
	type counted struct{ text, mark string }
	var known []counted
	for _, line := range strings.Split(core, "\n") {
		if _, _, body, ok := splitItem(line); ok {
			if mark := tallyMark.FindString(body); mark != "" {
				known = append(known, counted{strings.TrimSpace(strings.TrimSuffix(body, mark)), mark})
			}
		}
	}
	if len(known) == 0 {
		return peer
	}
	lines := strings.Split(peer, "\n")
	for i, line := range lines {
		mark, day, body, ok := splitItem(line)
		if !ok || body == "" || tallyMark.MatchString(body) {
			continue
		}
		best, score := "", 0.0
		mine := pairs(body)
		for _, c := range known {
			if c.text == body {
				best, score = c.mark, 1
				break
			}
			if s := overlap(mine, pairs(c.text)); s > score {
				best, score = c.mark, s
			}
		}
		if score < sameItem {
			continue
		}
		if day != "" {
			mark += "[" + day + "] "
		}
		lines[i] = mark + body + best
	}
	return strings.Join(lines, "\n")
}
