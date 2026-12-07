package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A schedule is the value of the field schedule: rules separated by "; ".
// Loose spellings are accepted and read as their canonical form, which is
// what the pages show.
type parsedSchedule struct {
	rules     []rule
	canonical string
	// duplicates are the rules that mean the same as one before them.
	duplicates []string
}

type tokKind uint8

const (
	tWord tokKind = iota
	tNum
	tOrd
	tTime
	tDate
	tComma
	tDash
)

type token struct {
	kind tokKind
	word string
	n    int // the number, the ordinal, or the minutes of a time
	date time.Time
}

var (
	lexDate   = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})`)
	lexClock  = regexp.MustCompile(`^(\d{1,2}):(\d{2})(?:\s?([ap])\.?m\b\.?)?`)
	lexHour   = regexp.MustCompile(`^(\d{1,2})\s?([ap])\.?m\b\.?`)
	lexOrd    = regexp.MustCompile(`^(\d+)(?:st|nd|rd|th)\b`)
	lexNumber = regexp.MustCompile(`^\d+`)
	lexWord   = regexp.MustCompile(`^[a-z]+\.?`)
)

// lex splits one rule, already in lower case, into tokens.
func lex(text string) ([]token, error) {
	var out []token
	for text = strings.TrimSpace(text); text != ""; text = strings.TrimSpace(text) {
		switch m := lexDate.FindStringSubmatch(text); {
		case m != nil:
			d, err := time.Parse(time.DateOnly, m[0])
			if err != nil {
				return nil, fmt.Errorf("「%s」は日付として読めません。2026-12-07のように書いてください", m[0])
			}
			out, text = append(out, token{kind: tDate, date: d}), text[len(m[0]):]
			continue
		}
		if m := lexClock.FindStringSubmatch(text); m != nil {
			minutes, err := clockMinutes(m[1], m[2], m[3])
			if err != nil {
				return nil, err
			}
			out, text = append(out, token{kind: tTime, n: minutes}), text[len(m[0]):]
			continue
		}
		if m := lexHour.FindStringSubmatch(text); m != nil {
			minutes, err := clockMinutes(m[1], "00", m[2])
			if err != nil {
				return nil, err
			}
			out, text = append(out, token{kind: tTime, n: minutes}), text[len(m[0]):]
			continue
		}
		if m := lexOrd.FindStringSubmatch(text); m != nil {
			n, _ := strconv.Atoi(m[1])
			out, text = append(out, token{kind: tOrd, n: n}), text[len(m[0]):]
			continue
		}
		if m := lexNumber.FindString(text); m != "" {
			n, err := strconv.Atoi(m)
			if err != nil || n > 100000 {
				return nil, fmt.Errorf("「%s」は大きすぎます", m)
			}
			out, text = append(out, token{kind: tNum, n: n}), text[len(m):]
			continue
		}
		if m := lexWord.FindString(text); m != "" {
			out, text = append(out, token{kind: tWord, word: strings.TrimSuffix(m, ".")}), text[len(m):]
			continue
		}
		switch text[0] {
		case ',', '&':
			out = append(out, token{kind: tComma})
		case '-':
			out = append(out, token{kind: tDash})
		default:
			r := []rune(text)[0]
			if r > 127 {
				return nil, fmt.Errorf("scheduleは英語の言葉で書いてください。「%c」は使えません", r)
			}
			return nil, fmt.Errorf("「%c」は読めない文字です", r)
		}
		text = text[1:]
	}
	return out, nil
}

func clockMinutes(hour, minute, half string) (int, error) {
	h, _ := strconv.Atoi(hour)
	m, _ := strconv.Atoi(minute)
	if half != "" {
		if h < 1 || h > 12 || m > 59 {
			return 0, fmt.Errorf("「%s:%s %sm」は時刻として読めません", hour, minute, half)
		}
		h %= 12
		if half == "p" {
			h += 12
		}
	}
	if h > 23 || m > 59 {
		return 0, fmt.Errorf("「%s:%s」は時刻として読めません。時刻は00:00から23:59で書いてください", hour, minute)
	}
	return h*60 + m, nil
}

// tidy turns the words that stand for others into the words the parser reads.
func tidy(in []token) []token {
	var out []token
	word := func(w ...string) {
		for _, x := range w {
			out = append(out, token{kind: tWord, word: x})
		}
	}
	for i := 0; i < len(in); i++ {
		t := in[i]
		prev := func() token {
			if len(out) == 0 {
				return token{kind: tComma}
			}
			return out[len(out)-1]
		}
		if t.kind == tTime && i+2 < len(in) && in[i+1].kind == tDash && in[i+2].kind == tTime {
			word("from")
			out = append(out, t)
			word("to")
			out, i = append(out, in[i+2]), i+2
			continue
		}
		if t.kind != tWord {
			if t.kind == tComma && prev().kind == tComma {
				continue
			}
			out = append(out, t)
			continue
		}
		switch t.word {
		case "noon":
			out = append(out, token{kind: tTime, n: 720})
		case "midnight":
			out = append(out, token{kind: tTime, n: 0})
		case "between":
			if i+3 < len(in) && in[i+1].kind == tTime && in[i+2].word == "and" && in[i+3].kind == tTime {
				word("from")
				out = append(out, in[i+1])
				word("to")
				out, i = append(out, in[i+3]), i+3
			} else {
				out = append(out, t)
			}
		case "and":
			if prev().kind != tComma {
				out = append(out, token{kind: tComma})
			}
		case "through", "thru":
			out = append(out, token{kind: tDash})
		case "at", "the":
		case "each", "every":
			if p := prev(); p.kind != tWord || p.word != "of" {
				word("every")
			}
		case "everyday", "daily":
			word("every", "day")
		case "hourly":
			word("every", "hour")
		case "monthly":
			word("of", "month")
		case "businessday", "businessdays":
			word("business", "day")
		case "on":
			if i+1 < len(in) && in[i+1].kind == tDate {
				continue
			}
			out = append(out, t)
		case "to":
			if p := prev(); i+1 < len(in) && p.kind == tWord && isDayName(p.word) && in[i+1].kind == tWord && isDayName(in[i+1].word) {
				out = append(out, token{kind: tDash})
			} else {
				out = append(out, t)
			}
		default:
			out = append(out, t)
		}
	}
	return out
}

var dayWords = map[string]time.Weekday{}

func init() {
	for day, names := range [...][]string{
		{"sun", "sunday", "sundays", "su"},
		{"mon", "monday", "mondays", "mo"},
		{"tue", "tues", "tuesday", "tuesdays", "tu"},
		{"wed", "wednesday", "wednesdays", "we"},
		{"thu", "thur", "thurs", "thursday", "thursdays", "th"},
		{"fri", "friday", "fridays", "fr"},
		{"sat", "saturday", "saturdays", "sa"},
	} {
		for _, name := range names {
			dayWords[name] = time.Weekday(day)
		}
	}
}

func isDayName(w string) bool { _, ok := dayWords[w]; return ok }

var monthWords = map[string]int{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3, "apr": 4, "april": 4,
	"may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7, "aug": 8, "august": 8,
	"sep": 9, "sept": 9, "september": 9, "oct": 10, "october": 10, "nov": 11, "november": 11, "dec": 12, "december": 12,
}

var ordinalWords = map[string]int{"last": lastOrdinal, "final": lastOrdinal}

func init() {
	ones := []string{"", "first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth"}
	for n, w := range ones[1:] {
		ordinalWords[w] = n + 1
	}
	for n, w := range []string{"tenth", "eleventh", "twelfth", "thirteenth", "fourteenth", "fifteenth", "sixteenth", "seventeenth", "eighteenth", "nineteenth"} {
		ordinalWords[w] = n + 10
	}
	ordinalWords["twentieth"], ordinalWords["thirtieth"] = 20, 30
	for n, w := range ones[1:] {
		ordinalWords["twenty"+w] = n + 21
	}
	ordinalWords["thirtyfirst"] = 31
}

type unit uint8

const (
	noUnit unit = iota
	unitSecond
	unitMinute
	unitHour
	unitDay
	unitWeek
	unitMonth
)

func unitOf(w string) unit {
	switch w {
	case "second", "seconds", "sec", "secs", "s":
		return unitSecond
	case "minute", "minutes", "min", "mins", "m":
		return unitMinute
	case "hour", "hours", "hr", "hrs", "h":
		return unitHour
	case "day", "days", "d":
		return unitDay
	case "week", "weeks", "w", "wk", "wks":
		return unitWeek
	case "month", "months":
		return unitMonth
	}
	return noUnit
}

type parser struct {
	toks []token
	i    int
}

func (p *parser) peek() token {
	if p.i >= len(p.toks) {
		return token{kind: tComma, word: "\x00"}
	}
	return p.toks[p.i]
}

func (p *parser) eof() bool { return p.i >= len(p.toks) }

func (p *parser) word(w string) bool {
	if t := p.peek(); t.kind == tWord && t.word == w {
		p.i++
		return true
	}
	return false
}

func (p *parser) comma() bool {
	if p.peek().kind == tComma && !p.eof() {
		p.i++
		return true
	}
	return false
}

func (p *parser) describe() string {
	t := p.peek()
	switch {
	case p.eof():
		return "規則の終わり"
	case t.kind == tWord:
		return "「" + t.word + "」"
	case t.kind == tNum:
		return "「" + strconv.Itoa(t.n) + "」"
	case t.kind == tTime:
		return "時刻の「" + clock(t.n) + "」"
	case t.kind == tDate:
		return "日付の「" + t.date.Format(time.DateOnly) + "」"
	}
	return "記号"
}

func (p *parser) unexpected() error {
	if t := p.peek(); t.kind == tNum && !p.eof() {
		return fmt.Errorf("「%d」は時刻として読めません。09:00や9amのように書いてください", t.n)
	}
	if t := p.peek(); t.kind == tWord && (t.word == "workday" || t.word == "workdays" || t.word == "working") {
		return fmt.Errorf("「%s」は、平日（weekday）と営業日（business day）のどちらの意味か決められません。どちらかで書いてください", t.word)
	}
	return fmt.Errorf("%sの意味が分かりません", p.describe())
}

// dayList reads "mon,wed-fri".
func (p *parser) dayList() (uint8, bool) {
	var mask uint8
	for {
		t := p.peek()
		day, ok := dayWords[t.word]
		if t.kind != tWord || !ok {
			return mask, mask != 0
		}
		p.i++
		mask |= 1 << day
		if p.peek().kind == tDash && !p.eof() {
			p.i++
			end, ok := dayWords[p.peek().word]
			if !ok {
				return mask, false
			}
			p.i++
			for d := day; d != end; d = (d + 1) % 7 {
				mask |= 1 << d
			}
			mask |= 1 << end
		}
		if !p.comma() {
			return mask, true
		}
	}
}

// kind reads the days of an every or ordinal rule.
func (p *parser) kind() (days, bool) {
	start := p.i
	switch {
	case p.word("day"), p.word("days"):
		return days{kind: kindDay}, true
	case p.word("weekday"), p.word("weekdays"):
		return days{kind: kindWeekday}, true
	case p.word("business"):
		if p.word("day") || p.word("days") {
			return days{kind: kindBusiness}, true
		}
	}
	p.i = start
	if mask, ok := p.dayList(); ok {
		return days{kind: kindNames, mask: mask}, true
	}
	p.i = start
	return days{}, false
}

// numbers reads a list of ordinals or days of the month.
func (p *parser) numbers() (list []int) {
	for {
		t := p.peek()
		switch {
		case t.kind == tNum && !p.eof():
			list = append(list, t.n)
		case t.kind == tOrd:
			list = append(list, t.n)
		case t.kind == tWord && ordinalWords[t.word] != 0:
			list = append(list, ordinalWords[t.word])
		default:
			return list
		}
		p.i++
		if !p.comma() {
			return list
		}
	}
}

func (p *parser) months() (uint16, bool) {
	var mask uint16
	for {
		m, ok := monthWords[p.peek().word]
		if p.peek().kind != tWord || !ok {
			return mask, mask != 0
		}
		p.i++
		mask |= 1 << m
		if p.peek().kind == tDash && !p.eof() {
			p.i++
			end, ok := monthWords[p.peek().word]
			if !ok {
				return mask, false
			}
			p.i++
			for x := m; x != end; x = x%12 + 1 {
				mask |= 1 << x
			}
			mask |= 1 << end
		}
		if !p.comma() {
			return mask, true
		}
	}
}

// draft is what a rule says, before it is checked as a whole.
type draft struct {
	rule
	monthsN      int  // every N months
	daySpec      bool // "on 1st" after every N months
	onDays       bool
	of           bool
	synchronized bool
}

// head reads the start of a rule: what kind of rule it is.
func (p *parser) head(d *draft) error {
	if !p.word("every") {
		list := p.numbers()
		if len(list) == 0 {
			return p.unexpected()
		}
		if p.peek().kind == tWord && p.peek().word == "of" {
			d.form, d.nums = formDates, list
			if slices.Contains(list, lastOrdinal) {
				return errors.New("月末は「last day of month」と書いてください")
			}
			return nil
		}
		kind, ok := p.kind()
		if !ok {
			return p.unexpected()
		}
		d.form, d.ords, d.days = formOrdinal, list, kind
		return nil
	}
	n := 1
	if p.word("other") {
		n = 2
	} else if t := p.peek(); t.kind == tNum && !p.eof() {
		n = t.n
		p.i++
	}
	if n < 1 {
		return errors.New("間隔には1以上の数を書いてください")
	}
	switch u := unitOf(p.peek().word); {
	case p.peek().kind == tWord && u == unitSecond && n > 1, p.peek().kind == tWord && u == unitSecond && p.toks[p.i-1].kind == tNum:
		p.i++
		d.form, d.step = formInterval, time.Duration(n)*time.Second
	case p.peek().kind == tWord && u == unitMinute:
		p.i++
		d.form, d.step = formInterval, time.Duration(n)*time.Minute
	case p.peek().kind == tWord && u == unitHour:
		p.i++
		d.form, d.step = formInterval, time.Duration(n)*time.Hour
	case p.peek().kind == tWord && u == unitWeek:
		p.i++
		d.form, d.n = formEveryWeeks, n
	case p.peek().kind == tWord && u == unitMonth:
		p.i++
		d.monthsN = n
	case n > 1 && p.peek().kind == tWord && u == unitDay:
		p.i++
		d.form, d.n = formEveryDays, n
	default:
		if n > 1 {
			return fmt.Errorf("「every %d」のあとには、minutes、hours、days、weeks、monthsのどれかを書いてください", n)
		}
		kind, ok := p.kind()
		if !ok {
			return p.unexpected()
		}
		d.form, d.days = formEvery, kind
	}
	return nil
}

// modifiers read what follows the head, in any order.
func (p *parser) modifiers(d *draft) error {
	for !p.eof() {
		t := p.peek()
		switch {
		case t.kind == tTime:
			for p.peek().kind == tTime {
				d.times = append(d.times, p.peek().n)
				p.i++
				if !p.comma() {
					break
				}
			}
		case p.word("from"):
			if t := p.peek(); t.kind == tDate {
				d.start, p.i = t.date, p.i+1
				continue
			}
			from := p.peek()
			if from.kind != tTime {
				return p.unexpected()
			}
			p.i++
			if !p.word("to") || p.peek().kind != tTime {
				return errors.New("範囲は「from 09:00 to 17:00」のように書いてください")
			}
			d.ranged, d.from, d.to = true, from.n, p.peek().n
			p.i++
		case p.word("starting"), p.word("since"):
			p.word("on")
			p.word("from")
			if p.peek().kind != tDate {
				return errors.New("starting のあとには、2026-12-07のように日付を書いてください")
			}
			d.start, p.i = p.peek().date, p.i+1
		case p.word("on"):
			if d.monthsN > 0 {
				list := p.numbers()
				if len(list) == 0 {
					return p.unexpected()
				}
				if kind, ok := p.kind(); ok {
					d.form, d.ords, d.days = formOrdinal, list, kind
				} else {
					d.form, d.nums = formDates, list
				}
				d.daySpec = true
				continue
			}
			kind, ok := p.kind()
			if !ok {
				return p.unexpected()
			}
			d.onDays, d.days = true, kind
		case p.word("of"):
			d.of = true
			switch {
			case p.word("month"):
			case p.word("week"):
				d.week = true
			default:
				months, ok := p.months()
				if !ok {
					return p.unexpected()
				}
				d.months = months
			}
		case p.word("synchronized"):
			d.synchronized = true
		case t.kind == tComma:
			p.i++
		default:
			return p.unexpected()
		}
	}
	return nil
}

var exampleStart = "「starting 2026-12-07」のように書き足してください"

// finish checks the draft as a whole and makes it canonical.
func (d draft) finish() (rule, error) {
	r := d.rule
	if d.monthsN > 0 {
		if !d.daySpec {
			return r, errors.New("何か月ごとの規則には、「on 1st」のように日を書いてください")
		}
		if 12%d.monthsN != 0 {
			return r, errors.New("何か月ごとの間隔は、1、2、3、4、6、12のどれかにしてください")
		}
		if d.monthsN > 1 {
			if r.start.IsZero() {
				return r, errors.New("何か月ごとの規則には、数え始める日が要ります。" + exampleStart)
			}
			r.months = 0
			for m := int(r.start.Month()); m < int(r.start.Month())+12; m += d.monthsN {
				r.months |= 1 << ((m-1)%12 + 1)
			}
		}
	}
	if r.form == formInterval {
		return d.interval()
	}
	if d.ranged || d.synchronized {
		return r, errors.New("from、to、synchronizedは、分や時間ごとの規則にだけ書けます")
	}
	if len(r.times) == 0 {
		return r, errors.New("時刻がありません。「" + strings.Join(strings.Fields(r.String()), " ") + " 09:00」のように時刻を書き足してください")
	}
	r.times = sortedSet(r.times)
	switch r.form {
	case formEveryDays:
		if d.onDays || d.of {
			return r, errors.New("何日おきの規則には、onやofを書けません")
		}
		if r.start.IsZero() {
			return r, errors.New("何日おきや何週おきの規則には、数え始める日が要ります。" + exampleStart)
		}
	case formEveryWeeks:
		if !d.onDays || d.of {
			return r, errors.New("何週おきの規則には、「on mon」のように曜日を書いてください")
		}
		switch r.days.kind {
		case kindWeekday:
			r.days = days{kind: kindNames, mask: weekdayMask}
		case kindNames:
		default:
			return r, errors.New("何週おきの規則の曜日は、monのような曜日の名前で書いてください")
		}
		if r.n == 1 {
			r.form = formEvery
			break
		}
		if r.start.IsZero() {
			return r, errors.New("何日おきや何週おきの規則には、数え始める日が要ります。" + exampleStart)
		}
	case formEvery:
		if d.onDays || r.week {
			return r, errors.New("毎日や毎週の規則には、onや「of week」を書けません")
		}
	case formOrdinal:
		if d.onDays || r.week && r.months != 0 {
			return r, errors.New("序数の規則には、onを書けません。範囲は「of week」「of month」か月の名前のどれか1つです")
		}
		r.ords = sortedSet(r.ords)
		for _, o := range r.ords {
			if o < 1 || o > lastOrdinal {
				return r, errors.New("序数は1stから31stかlastで書いてください")
			}
		}
	case formDates:
		if d.onDays || r.week {
			return r, errors.New("日付の規則は「1,15 of month」のように書いてください")
		}
		r.nums = sortedSet(r.nums)
		for _, n := range r.nums {
			if n < 1 || n > 31 {
				return r, errors.New("日は1から31で書いてください")
			}
		}
	}
	if r.form == formEvery && r.days.kind == kindNames && r.days.mask == weekdayMask {
		r.days = days{kind: kindWeekday}
	}
	return r, nil
}

func (d draft) interval() (rule, error) {
	r := d.rule
	if len(r.times) > 0 || d.of {
		return r, errors.New("分や時間ごとの規則には、時刻の一覧やofを書けません。範囲は「from 09:00 to 17:00」と書いてください")
	}
	if r.step%time.Minute != 0 {
		return r, errors.New("Laciaの繰り返しは1分単位です。60秒の倍数か、minutesで書いてください")
	}
	if r.step < time.Minute || r.step > 24*time.Hour {
		return r, errors.New("間隔は1分から24時間までで書いてください")
	}
	if d.synchronized && (24*time.Hour)%r.step != 0 {
		return r, errors.New("synchronizedを書くときは、24時間を割り切れる間隔にしてください")
	}
	if r.days.kind == kindNames && r.days.mask == weekdayMask {
		r.days = days{kind: kindWeekday}
	}
	return r, nil
}

func sortedSet(list []int) []int {
	list = slices.Clone(list)
	slices.Sort(list)
	return slices.Compact(list)
}

// parseRule reads one rule in any accepted spelling.
func parseRule(text string) (rule, error) {
	toks, err := lex(strings.ToLower(text))
	if err != nil {
		return rule{}, err
	}
	p := &parser{toks: tidy(toks)}
	var d draft
	if err := p.head(&d); err != nil {
		return rule{}, err
	}
	if err := p.modifiers(&d); err != nil {
		return rule{}, err
	}
	r, err := d.finish()
	if err != nil {
		return r, err
	}
	if !r.ever() {
		return r, errors.New("この規則に合う日は、これから1度も来ません。日付か月を見直してください")
	}
	return r, nil
}

// ever reports whether the rule runs on some day in eight years, which every
// date of the calendar, February 29 included, has.
func (r rule) ever() bool {
	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if r.start.After(from) {
		from = r.start
	}
	for d := from; d.Before(from.AddDate(8, 0, 0)); d = d.AddDate(0, 0, 1) {
		if r.on(d, nil) {
			return true
		}
	}
	return false
}

var counters = [...]string{"", "1つ目", "2つ目", "3つ目", "4つ目", "5つ目", "6つ目", "7つ目", "8つ目", "9つ目"}

func counter(i int) string {
	if i < len(counters) {
		return counters[i]
	}
	return strconv.Itoa(i) + "番目"
}

var spaces = regexp.MustCompile(`\s+`)

// parseSchedule reads the value of schedule.
func parseSchedule(text string) (parsedSchedule, error) {
	var s parsedSchedule
	var canonical []string
	n := 0
	for _, part := range strings.Split(text, ";") {
		part = spaces.ReplaceAllString(strings.TrimSpace(part), " ")
		if part == "" {
			continue
		}
		n++
		r, err := parseRule(part)
		if err != nil {
			return s, fmt.Errorf("scheduleの%sの規則「%s」：%w", counter(n), part, err)
		}
		if c := r.String(); slices.Contains(canonical, c) {
			s.duplicates = append(s.duplicates, fmt.Sprintf("scheduleの%sの規則「%s」は、前の規則と同じ意味なので使いません。", counter(n), part))
		} else {
			canonical, s.rules = append(canonical, c), append(s.rules, r)
		}
	}
	if n == 0 {
		return s, errors.New("scheduleに規則がありません")
	}
	s.canonical = strings.Join(canonical, "; ")
	return s, nil
}

var canonicalRules sync.Map // canonical text -> []rule

// rulesOf reads a canonical schedule, which was checked when it was loaded.
func rulesOf(canonical string) []rule {
	if cached, ok := canonicalRules.Load(canonical); ok {
		return cached.([]rule)
	}
	s, err := parseSchedule(canonical)
	if err != nil {
		return nil
	}
	canonicalRules.Store(canonical, s.rules)
	return s.rules
}
