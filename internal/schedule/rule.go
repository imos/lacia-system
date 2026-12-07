package schedule

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/calendar"
)

// A rule is one of the rules of a schedule, separated by "; ". Its canonical
// text is what String returns; docs/design/schedules.md has the grammar.
type rule struct {
	form form
	// step is the interval of an interval rule, a whole number of minutes.
	step     time.Duration
	ranged   bool
	from, to int // minutes of the day, both included
	// days are the days an every rule runs on, the days an ordinal rule
	// counts, the weekdays of every N weeks, or the filter of an interval
	// rule.
	days   days
	ords   []int // 1 to 31, and lastOrdinal, ascending
	week   bool  // the ordinals count within the week instead of the month
	months uint16
	nums   []int // days of the month
	n      int   // every n days or weeks
	times  []int // minutes of the day, ascending
	start  time.Time
}

type form uint8

const (
	formInterval   form = iota // every 30 minutes from 09:00 to 17:00 on weekdays
	formEvery                  // every mon 09:00
	formOrdinal                // last fri of month 18:00
	formDates                  // 1,15 of month 09:00
	formEveryDays              // every 2 days 09:00 starting 2026-12-07
	formEveryWeeks             // every 2 weeks on fri 17:00 starting 2026-12-11
)

const lastOrdinal = 32

type dayKind uint8

const (
	kindDay dayKind = iota
	kindWeekday
	kindBusiness
	kindNames
)

// days are the days of a rule. mask has bit time.Weekday for kindNames.
type days struct {
	kind dayKind
	mask uint8
}

const weekdayMask uint8 = 0b0111110

var (
	dayNames   = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	monthNames = [...]string{"", "jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
)

// date is a calendar date, kept as midnight UTC so that days are 24 hours.
func date(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }

// monday is the first day of the week of d.
func monday(d time.Time) time.Time { return d.AddDate(0, 0, -(int(d.Weekday())+6)%7) }

// businessDay reports whether d is a working day: Monday to Friday, except
// Japanese national holidays, December 29 to January 3, and the days the
// records add.
func businessDay(d time.Time, off map[string]bool) bool {
	if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		return false
	}
	m, day := d.Month(), d.Day()
	if m == time.December && day >= 29 || m == time.January && day <= 3 {
		return false
	}
	key := d.Format(time.DateOnly)
	return calendar.Holiday(key) == "" && !off[key]
}

func (k days) has(d time.Time, off map[string]bool) bool {
	switch k.kind {
	case kindWeekday:
		return weekdayMask&(1<<d.Weekday()) != 0
	case kindBusiness:
		return businessDay(d, off)
	case kindNames:
		return k.mask&(1<<d.Weekday()) != 0
	}
	return true
}

func (r rule) monthOK(d time.Time) bool { return r.months == 0 || r.months&(1<<d.Month()) != 0 }

// on reports whether the rule runs on the date d. For an interval rule that
// crosses midnight, d is the day the range starts.
func (r rule) on(d time.Time, off map[string]bool) bool {
	if !r.start.IsZero() && d.Before(r.start) {
		return false
	}
	switch r.form {
	case formInterval, formEvery:
		return r.monthOK(d) && r.days.has(d, off)
	case formDates:
		return r.monthOK(d) && slices.Contains(r.nums, d.Day())
	case formEveryDays:
		return daysBetween(r.start, d)%r.n == 0
	case formEveryWeeks:
		return r.days.has(d, off) && daysBetween(monday(r.start), monday(d))/7%r.n == 0
	}
	return r.monthOK(d) && r.ordinalOn(d, off)
}

// ordinalOn counts the days of the week or the month of d. With names, each
// weekday is counted on its own: "1st mon,thu" is the first of each.
func (r rule) ordinalOn(d time.Time, off map[string]bool) bool {
	if !r.days.has(d, off) {
		return false
	}
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := first.AddDate(0, 1, 0)
	if r.week {
		first = monday(d)
		end = first.AddDate(0, 0, 7)
	}
	same := func(x time.Time) bool {
		if r.days.kind == kindNames {
			return x.Weekday() == d.Weekday()
		}
		return r.days.has(x, off)
	}
	before, after := 0, 0
	for x := first; x.Before(end); x = x.AddDate(0, 0, 1) {
		switch {
		case !same(x):
		case x.Before(d):
			before++
		case x.After(d):
			after++
		}
	}
	return slices.Contains(r.ords, before+1) || after == 0 && slices.Contains(r.ords, lastOrdinal)
}

// slots are the times the rule runs for the date d, in loc. A time that the
// clock skips is left out.
func (r rule) slots(d time.Time, loc *time.Location, off map[string]bool) []time.Time {
	if !r.on(d, off) {
		return nil
	}
	var offsets []time.Duration
	if r.form == formInterval {
		begin, end := time.Duration(0), 24*time.Hour-time.Nanosecond
		if r.ranged {
			begin, end = time.Duration(r.from)*time.Minute, time.Duration(r.to)*time.Minute
			if r.to < r.from {
				end += 24 * time.Hour
			}
		}
		for at := begin; at <= end; at += r.step {
			offsets = append(offsets, at)
		}
	} else {
		for _, m := range r.times {
			offsets = append(offsets, time.Duration(m)*time.Minute)
		}
	}
	var out []time.Time
	for _, offset := range offsets {
		at := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, int(offset), loc)
		want := d.Add(offset)
		if at.Year() == want.Year() && at.YearDay() == want.YearDay() && at.Hour() == want.Hour() && at.Minute() == want.Minute() && at.Second() == want.Second() {
			out = append(out, at)
		}
	}
	return out
}

func clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func ordinal(n int) string {
	if n == lastOrdinal {
		return "last"
	}
	suffix := "th"
	if n%100/10 != 1 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

func join[T any](items []T, text func(T) string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = text(item)
	}
	return strings.Join(parts, ",")
}

func nameList(mask uint8) string {
	var names []string
	for _, day := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
		if mask&(1<<day) != 0 {
			names = append(names, dayNames[day])
		}
	}
	return strings.Join(names, ",")
}

func monthList(months uint16) string {
	var names []string
	for m := 1; m <= 12; m++ {
		if months&(1<<m) != 0 {
			names = append(names, monthNames[m])
		}
	}
	return strings.Join(names, ",")
}

// kindText names the days; plural is the form after "on".
func (k days) text(plural bool) string {
	switch {
	case k.kind == kindWeekday && plural:
		return "weekdays"
	case k.kind == kindWeekday:
		return "weekday"
	case k.kind == kindBusiness && plural:
		return "business days"
	case k.kind == kindBusiness:
		return "business day"
	case k.kind == kindNames:
		return nameList(k.mask)
	}
	return "day"
}

func (r rule) scope() string {
	switch {
	case r.week:
		return "week"
	case r.months != 0:
		return monthList(r.months)
	}
	return "month"
}

// String is the canonical text of the rule.
func (r rule) String() string {
	var b strings.Builder
	times := join(r.times, clock)
	switch r.form {
	case formInterval:
		minutes := int(r.step / time.Minute)
		switch {
		case minutes == 1:
			b.WriteString("every minute")
		case minutes == 60:
			b.WriteString("every hour")
		case minutes%60 == 0:
			fmt.Fprintf(&b, "every %d hours", minutes/60)
		default:
			fmt.Fprintf(&b, "every %d minutes", minutes)
		}
		if r.ranged {
			fmt.Fprintf(&b, " from %s to %s", clock(r.from), clock(r.to))
		}
		if r.days.kind != kindDay {
			b.WriteString(" on " + r.days.text(true))
		}
	case formEvery:
		b.WriteString("every " + r.days.text(false))
		if r.months != 0 {
			b.WriteString(" of " + monthList(r.months))
		}
		b.WriteString(" " + times)
	case formOrdinal:
		fmt.Fprintf(&b, "%s %s of %s %s", join(r.ords, ordinal), r.days.text(false), r.scope(), times)
	case formDates:
		fmt.Fprintf(&b, "%s of %s %s", join(r.nums, strconv.Itoa), r.scope(), times)
	case formEveryDays:
		fmt.Fprintf(&b, "every %d days %s", r.n, times)
	case formEveryWeeks:
		fmt.Fprintf(&b, "every %d weeks on %s %s", r.n, nameList(r.days.mask), times)
	}
	if !r.start.IsZero() {
		b.WriteString(" starting " + r.start.Format(time.DateOnly))
	}
	return b.String()
}

var jaDays = [...]string{"日", "月", "火", "水", "木", "金", "土"}

func jaNames(mask uint8) string {
	var names []string
	for _, day := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
		if mask&(1<<day) != 0 {
			names = append(names, jaDays[day])
		}
	}
	return strings.Join(names, "、") + "曜日"
}

func jaList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], "、") + "と" + items[len(items)-1]
}

func jaMonths(months uint16) string {
	var names []string
	for m := 1; m <= 12; m++ {
		if months&(1<<m) != 0 {
			names = append(names, strconv.Itoa(m))
		}
	}
	return strings.Join(names, "、") + "月"
}

// kindJa names the days an ordinal counts.
func (k days) kindJa() string {
	switch k.kind {
	case kindWeekday:
		return "平日"
	case kindBusiness:
		return "営業日"
	case kindNames:
		return jaNames(k.mask)
	}
	return "日"
}

// everyJa names the days a rule runs on.
func (k days) everyJa() string {
	switch k.kind {
	case kindWeekday:
		return "平日"
	case kindBusiness:
		return "営業日"
	case kindNames:
		return "毎週" + jaNames(k.mask)
	}
	return "毎日"
}

func stepJa(step time.Duration) string {
	switch {
	case step%time.Hour == 0:
		return fmt.Sprintf("%d時間ごと", step/time.Hour)
	}
	return fmt.Sprintf("%d分ごと", step/time.Minute)
}

// Japanese describes the rule for the pages and lacia schedules.
func (r rule) Japanese() string {
	var clocks []string
	for _, m := range r.times {
		clocks = append(clocks, clock(m))
	}
	times := jaList(clocks)
	var text string
	switch r.form {
	case formInterval:
		switch {
		case r.ranged && r.days.kind == kindDay:
			text = fmt.Sprintf("毎日%sから%sまで%s", clock(r.from), clock(r.to), stepJa(r.step))
		case r.ranged:
			text = fmt.Sprintf("%sの%sから%sまで%s", r.days.everyJa(), clock(r.from), clock(r.to), stepJa(r.step))
		case r.days.kind == kindDay:
			text = stepJa(r.step)
		default:
			text = r.days.everyJa() + stepJa(r.step)
		}
	case formEvery:
		text = r.days.everyJa() + times
		if r.months != 0 {
			text = jaMonths(r.months) + "の" + text
		}
	case formOrdinal:
		var ords []string
		for _, o := range r.ords {
			if o == lastOrdinal {
				ords = append(ords, "最後")
			} else {
				ords = append(ords, fmt.Sprintf("第%d", o))
			}
		}
		which := strings.Join(ords, "、") + "の"
		switch {
		case len(r.ords) == 1 && r.ords[0] == 1:
			which = "最初の"
		case len(r.ords) == 1 && r.ords[0] == lastOrdinal:
			which = "最後の"
		}
		scope := "毎月"
		switch {
		case r.week:
			scope = "毎週"
		case r.months != 0:
			scope = jaMonths(r.months) + "の"
		}
		text = scope + which + r.days.kindJa() + times
	case formDates:
		var nums []string
		for _, n := range r.nums {
			nums = append(nums, strconv.Itoa(n))
		}
		scope := "毎月"
		if r.months != 0 {
			scope = jaMonths(r.months) + "の"
		}
		text = scope + strings.Join(nums, "、") + "日" + times
	case formEveryDays:
		return fmt.Sprintf("%sから%d日ごとの%s", r.start.Format(time.DateOnly), r.n, times)
	case formEveryWeeks:
		return fmt.Sprintf("%sから%d週ごとの%s%s", r.start.Format(time.DateOnly), r.n, jaNames(r.days.mask), times)
	}
	if !r.start.IsZero() {
		text += "（" + r.start.Format(time.DateOnly) + "から）"
	}
	return text
}

// usesBusinessDays reports whether the rule counts holidays.
func (r rule) usesBusinessDays() bool { return r.days.kind == kindBusiness }
