package schedule

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/calendar"
)

// plan is the rules the job runs by.
func (j Job) plan() []rule {
	if j.Schedule == "" {
		return nil
	}
	return rulesOf(j.Schedule)
}

// between lists the occurrences after lo and before hi, in order.
func (j Job) between(lo, hi time.Time) []time.Time {
	loc, rules := j.zone(), j.plan()
	var out []time.Time
	last := date(hi.In(loc))
	for d := date(lo.In(loc)).AddDate(0, 0, -1); !d.After(last); d = d.AddDate(0, 0, 1) {
		for _, r := range rules {
			for _, at := range r.slots(d, loc, j.daysOff) {
				if at.After(lo) && at.Before(hi) {
					out = append(out, at)
				}
			}
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}

// horizon is how far ahead or back a search looks: "29 of feb" comes once in
// four years, and a rule that never comes is refused when it is read.
const horizon = 8 * 366 * 24 * time.Hour

// after is the first occurrence strictly after t.
func (j Job) after(t time.Time) time.Time {
	for window := 48 * time.Hour; ; window *= 8 {
		window = min(window, horizon)
		if found := j.between(t, t.Add(window)); len(found) > 0 {
			return found[0]
		}
		if window == horizon {
			return time.Time{}
		}
	}
}

// upTo is the last occurrence at or before t, looking back no further than
// floor.
func (j Job) upTo(t, floor time.Time) time.Time {
	for window := 48 * time.Hour; ; window *= 8 {
		lo := t.Add(-window)
		if lo.Before(floor) {
			lo = floor
		}
		if found := j.between(lo, t.Add(time.Nanosecond)); len(found) > 0 {
			return found[len(found)-1]
		}
		if !lo.After(floor) {
			return time.Time{}
		}
	}
}

// Upcoming lists the next n occurrences after now.
func (j Job) Upcoming(now time.Time, n int) []time.Time {
	var out []time.Time
	if !j.Enabled || j.Err != "" {
		return nil
	}
	for at := now; len(out) < n; {
		if at = j.after(at); at.IsZero() {
			break
		}
		out = append(out, at)
	}
	return out
}

// interval reports whether the occurrence at comes from a rule that repeats
// within the day: it is always a little into its slot, and the next one
// replaces it.
func (j Job) interval(at time.Time) bool {
	loc := j.zone()
	d := date(at.In(loc))
	for _, r := range j.plan() {
		if r.form != formInterval {
			continue
		}
		for _, day := range []time.Time{d.AddDate(0, 0, -1), d} {
			if slices.ContainsFunc(r.slots(day, loc, j.daysOff), at.Equal) {
				return true
			}
		}
	}
	return false
}

// usesBusinessDays reports whether holidays decide when the job runs.
func (j Job) usesBusinessDays() bool {
	return slices.ContainsFunc(j.plan(), rule.usesBusinessDays)
}

// shiftNote tells why an occurrence of the first or last business day is not
// on the day it would be without holidays, such as "2027-01-11（月）が成人の日".
func (j Job) shiftNote(at time.Time) string {
	loc := j.zone()
	d := date(at.In(loc))
	for _, r := range j.plan() {
		if r.form != formOrdinal || r.days.kind != kindBusiness || len(r.ords) != 1 || !slices.ContainsFunc(r.slots(d, loc, j.daysOff), at.Equal) {
			continue
		}
		step := -1
		if r.ords[0] == lastOrdinal {
			step = 1
		} else if r.ords[0] != 1 {
			continue
		}
		var reasons []string
		for x := d.AddDate(0, 0, step); (r.week && monday(x).Equal(monday(d))) || (!r.week && x.Month() == d.Month()); x = x.AddDate(0, 0, step) {
			if !(days{kind: kindWeekday}).has(x, nil) {
				continue
			}
			key := x.Format(time.DateOnly)
			why := "年末年始の休み"
			switch name := calendar.Holiday(key); {
			case name != "":
				why = name
			case j.daysOff[key]:
				why = "記録で決めた休み"
			}
			reasons = append(reasons, fmt.Sprintf("%s（%s）が%s", key, jaDays[x.Weekday()], why))
		}
		if len(reasons) > 0 {
			if step < 0 {
				slices.Reverse(reasons)
			}
			return strings.Join(reasons, "、") + "のため"
		}
	}
	return ""
}

// HolidayNote tells, from January of the last year the holiday data covers,
// that business days beyond it count only weekends and the new year.
func (j Job) HolidayNote(now time.Time) string {
	if !j.usesBusinessDays() || now.Year() < calendar.LastHolidayYear() {
		return ""
	}
	return fmt.Sprintf("祝日のデータが%d年分までです。それより先の営業日は、土日と年末年始だけを休みとして数えています。", calendar.LastHolidayYear())
}

// Plan is the schedule, its meaning and the next three occurrences, for
// lacia schedules and the pages.
func (j Job) Plan(now time.Time) string {
	if j.Schedule == "" {
		return ""
	}
	var next []string
	for _, at := range j.Upcoming(now, 3) {
		text := at.In(j.zone()).Format("2006-01-02 15:04")
		if note := j.shiftNote(at); note != "" {
			text += "（" + note + "）"
		}
		next = append(next, text)
	}
	text := fmt.Sprintf("schedule: %s（%s）", j.Schedule, j.When())
	if len(next) > 0 {
		text += "\n次の3回　" + strings.Join(next, "、")
	}
	if j.Warning != "" {
		text += "\n警告　" + j.Warning
	}
	if note := j.HolidayNote(now); note != "" {
		text += "\nお知らせ　" + note
	}
	return text
}
