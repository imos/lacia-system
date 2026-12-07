package schedule

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/task"
)

func scheduled(t *testing.T, value string) Job {
	t.Helper()
	j := Job{Name: "S1012", ID: "S1012", Enabled: true}
	if err := parse("---\nid: S1012\nschedule: "+value+"\n---\n\n確認します。\n", &j); err != nil {
		t.Fatalf("%s: %v", value, err)
	}
	return j
}

func formatted(times []time.Time) string {
	var out []string
	for _, at := range times {
		out = append(out, at.In(task.JST).Format("2006-01-02 15:04"))
	}
	return strings.Join(out, ", ")
}

// The examples of the specification, with the next three runs after
// 2026-12-05 (Sat) 23:00.
func TestScheduleExamples(t *testing.T) {
	now := at("2026-12-05 23:00")
	for _, c := range []struct{ rule, next, ja string }{
		{"every 2 days 09:00 starting 2026-12-07", "2026-12-07 09:00, 2026-12-09 09:00, 2026-12-11 09:00", "2026-12-07から2日ごとの09:00"},
		{"every 3 weeks on mon 09:00 starting 2026-12-07", "2026-12-07 09:00, 2026-12-28 09:00, 2027-01-18 09:00", "2026-12-07から3週ごとの月曜日09:00"},
		{"every 15 minutes", "2026-12-05 23:15, 2026-12-05 23:30, 2026-12-05 23:45", "15分ごと"},
		{"every 2 hours", "2026-12-06 00:00, 2026-12-06 02:00, 2026-12-06 04:00", "2時間ごと"},
		{"every 90 minutes", "2026-12-06 00:00, 2026-12-06 01:30, 2026-12-06 03:00", "90分ごと"},
		{"last day of month 18:00", "2026-12-31 18:00, 2027-01-31 18:00, 2027-02-28 18:00", "毎月最後の日18:00"},
		{"every 2 weeks on fri 17:00 starting 2026-12-11", "2026-12-11 17:00, 2026-12-25 17:00, 2027-01-08 17:00", "2026-12-11から2週ごとの金曜日17:00"},
		{"1 of jan,apr,jul,oct 09:00", "2027-01-01 09:00, 2027-04-01 09:00, 2027-07-01 09:00", "1、4、7、10月の1日09:00"},
		{"1st business day of jan,apr,jul,oct 09:00", "2027-01-04 09:00, 2027-04-01 09:00, 2027-07-01 09:00", "1、4、7、10月の最初の営業日09:00"},
		{"last fri of month 18:00", "2026-12-25 18:00, 2027-01-29 18:00, 2027-02-26 18:00", "毎月最後の金曜日18:00"},
		{"every 30 minutes from 09:00 to 17:00 on weekdays", "2026-12-07 09:00, 2026-12-07 09:30, 2026-12-07 10:00", "平日の09:00から17:00まで30分ごと"},
		{"1st business day of week 09:00", "2026-12-07 09:00, 2026-12-14 09:00, 2026-12-21 09:00", "毎週最初の営業日09:00"},
		{"every day 09:00,17:00", "2026-12-06 09:00, 2026-12-06 17:00, 2026-12-07 09:00", "毎日09:00と17:00"},
	} {
		j := scheduled(t, c.rule)
		if j.Schedule != c.rule || j.Warning != "" {
			t.Errorf("%s: canonical %q, warning %q", c.rule, j.Schedule, j.Warning)
		}
		if got := formatted(j.Upcoming(now, 3)); got != c.next {
			t.Errorf("%s: next = %s, want %s", c.rule, got, c.next)
		}
		if got := j.When(); got != c.ja {
			t.Errorf("%s: When = %q, want %q", c.rule, got, c.ja)
		}
	}
}

func TestScheduleEdges(t *testing.T) {
	for _, c := range []struct{ rule, from, next string }{
		// The end of the range is included: 17 runs a day.
		{"every 30 minutes from 09:00 to 17:00 on weekdays", "2026-12-07 16:20", "2026-12-07 16:30, 2026-12-07 17:00, 2026-12-08 09:00"},
		// A range over midnight belongs to the day it starts, also for on.
		{"every hour from 22:00 to 02:00 on fri", "2026-12-11 21:00", "2026-12-11 22:00, 2026-12-11 23:00, 2026-12-12 00:00"},
		{"every hour from 22:00 to 02:00 on fri", "2026-12-12 01:30", "2026-12-12 02:00, 2026-12-18 22:00, 2026-12-18 23:00"},
		// A month without the 31st is skipped.
		{"31 of month 09:00", "2027-01-31 10:00", "2027-03-31 09:00, 2027-05-31 09:00, 2027-07-31 09:00"},
		{"29 of feb 09:00", "2026-12-05 23:00", "2028-02-29 09:00, 2032-02-29 09:00, 2036-02-29 09:00"},
		// The week of Coming of Age Day starts on Tuesday; December 28 is a
		// business day, and the new year holidays end on January 3.
		{"1st business day of week 09:00", "2026-12-27 00:00", "2026-12-28 09:00, 2027-01-04 09:00, 2027-01-12 09:00"},
		{"every business day 09:00", "2026-12-28 10:00", "2027-01-04 09:00, 2027-01-05 09:00, 2027-01-06 09:00"},
		{"last business day of month 18:00", "2027-04-01 00:00", "2027-04-30 18:00, 2027-05-31 18:00, 2027-06-30 18:00"},
		// Weekdays include holidays.
		{"every weekday 09:00", "2027-01-10 10:00", "2027-01-11 09:00, 2027-01-12 09:00, 2027-01-13 09:00"},
		// Each weekday of a list is counted on its own.
		{"1st,3rd mon,thu of month 09:00", "2026-12-01 00:00", "2026-12-03 09:00, 2026-12-07 09:00, 2026-12-17 09:00"},
		// starting is a lower bound for every rule.
		{"every mon 09:00 starting 2027-01-01", "2026-12-05 23:00", "2027-01-04 09:00, 2027-01-11 09:00, 2027-01-18 09:00"},
		{"every 2 weeks on mon 09:00 starting 2026-12-09", "2026-12-01 00:00", "2026-12-21 09:00, 2027-01-04 09:00, 2027-01-18 09:00"},
		// Several rules: a time two rules share runs once.
		{"every weekday 09:00,17:00; every sat,sun 11:00; every fri 17:00", "2026-12-04 10:00", "2026-12-04 17:00, 2026-12-05 11:00, 2026-12-06 11:00"},
		// Beyond the holiday data, only weekends and the new year are off.
		{"1st business day of week 09:00", "2028-01-01 00:00", "2028-01-04 09:00, 2028-01-10 09:00, 2028-01-17 09:00"},
	} {
		j := scheduled(t, c.rule)
		if got := formatted(j.Upcoming(at(c.from), 3)); got != c.next {
			t.Errorf("%s after %s: %s, want %s", c.rule, c.from, got, c.next)
		}
	}
}

func TestScheduleShiftAndHolidayNotes(t *testing.T) {
	j := scheduled(t, "1st business day of week 09:00")
	plan := j.Plan(at("2027-01-05 10:00"))
	if !strings.Contains(plan, "2027-01-12 09:00（2027-01-11（月）が成人の日のため）") || !strings.Contains(plan, "祝日のデータが2027年分までです") {
		t.Errorf("plan = %s", plan)
	}
	if note := j.HolidayNote(at("2026-12-05 10:00")); note != "" {
		t.Errorf("note before the last year = %q", note)
	}
	if note := scheduled(t, "every day 09:00").HolidayNote(at("2027-06-01 10:00")); note != "" {
		t.Errorf("a schedule without business days was told: %q", note)
	}
}

// Days off of the records are not business days, and a week without any
// has no first business day.
func TestBusinessDaysOff(t *testing.T) {
	j := scheduled(t, "1st business day of week 09:00")
	j.daysOff, _ = daysOff([]string{"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"})
	if got := formatted(j.Upcoming(at("2026-12-06 00:00"), 2)); got != "2026-12-14 09:00, 2026-12-21 09:00" {
		t.Errorf("next = %s", got)
	}
	if _, err := daysOff([]string{"2027-8-13"}); err == nil {
		t.Error("a date in another form was accepted")
	}
}

func TestScheduleDaylightSaving(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	j := scheduled(t, "every day 02:30; every hour from 00:00 to 03:00")
	j.location = ny
	from := time.Date(2027, 3, 13, 23, 0, 0, 0, ny)
	var got []string
	for _, at := range j.Upcoming(from, 6) {
		got = append(got, at.In(ny).Format("01-02 15:04 MST"))
	}
	// 02:00 and 02:30 do not exist on March 14.
	if want := "03-14 00:00 EST, 03-14 01:00 EST, 03-14 03:00 EDT, 03-15 00:00 EDT, 03-15 01:00 EDT, 03-15 02:00 EDT"; strings.Join(got, ", ") != want {
		t.Errorf("spring: %s", strings.Join(got, ", "))
	}
	// 01:00 comes twice on November 7: it runs once.
	from = time.Date(2027, 11, 7, 0, 30, 0, 0, ny)
	got = nil
	for _, at := range j.Upcoming(from, 3) {
		got = append(got, at.In(ny).Format("15:04"))
	}
	if strings.Join(got, ", ") != "01:00, 02:00, 02:30" {
		t.Errorf("fall: %s", strings.Join(got, ", "))
	}
}

// Every row of the table of loose spellings reads as its canonical form.
func TestScheduleLooseSpellings(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Every 2 Hours", "every 2 hours"},
		{"every 30 mins", "every 30 minutes"},
		{"every 30 min", "every 30 minutes"},
		{"every 30m", "every 30 minutes"},
		{"every 2h", "every 2 hours"},
		{"every 2 hrs", "every 2 hours"},
		{"every 120 seconds", "every 2 minutes"},
		{"every 120 secs", "every 2 minutes"},
		{"every 120s", "every 2 minutes"},
		{"every 1 minutes", "every minute"},
		{"every 60 minutes", "every hour"},
		{"every 1 hours", "every hour"},
		{"hourly", "every hour"},
		{"every 120 minutes", "every 2 hours"},
		{"every 2 hours synchronized", "every 2 hours"},
		{"every monday at 9am", "every mon 09:00"},
		{"every mondays 9 am", "every mon 09:00"},
		{"every mon. 09:00", "every mon 09:00"},
		{"every mo,tues,thurs 9:00", "every mon,tue,thu 09:00"},
		{"every mon-fri 09:00", "every weekday 09:00"},
		{"every monday through friday 09:00", "every weekday 09:00"},
		{"every monday to friday 09:00", "every weekday 09:00"},
		{"every fri, mon and wed 17:00, 09:00", "every mon,wed,fri 09:00,17:00"},
		{"every mon & wed 09:00", "every mon,wed 09:00"},
		{"every weekdays 09:00", "every weekday 09:00"},
		{"every businessday 09:00", "every business day 09:00"},
		{"every business days 09:00", "every business day 09:00"},
		{"everyday 09:00", "every day 09:00"},
		{"daily 9:00", "every day 09:00"},
		{"every 1 days 09:00", "every day 09:00"},
		{"every 1 weeks on mon 09:00", "every mon 09:00"},
		{"every week on mon 09:00", "every mon 09:00"},
		{"every other day 09:00 starting on 2026-12-07", "every 2 days 09:00 starting 2026-12-07"},
		{"every 2 d 09:00 from 2026-12-07", "every 2 days 09:00 starting 2026-12-07"},
		{"every other week on friday 5pm since 2026-12-11", "every 2 weeks on fri 17:00 starting 2026-12-11"},
		{"every 2 wks on mon-fri 09:00 starting 2026-12-07", "every 2 weeks on mon,tue,wed,thu,fri 09:00 starting 2026-12-07"},
		{"every 30 minutes between 9:00 and 17:00 on mon-fri", "every 30 minutes from 09:00 to 17:00 on weekdays"},
		{"every 30 minutes 9:00-17:00 on weekday", "every 30 minutes from 09:00 to 17:00 on weekdays"},
		{"every 30 minutes from 9am to 5pm on business day", "every 30 minutes from 09:00 to 17:00 on business days"},
		{"the last friday of the month at 6pm", "last fri of month 18:00"},
		{"final fri of every month 18:00", "last fri of month 18:00"},
		{"last fri of each month 18:00", "last fri of month 18:00"},
		{"last fri monthly 18:00", "last fri of month 18:00"},
		{"first and third tuesday 09:00", "1st,3rd tue of month 09:00"},
		{"1st,3rd tue 09:00", "1st,3rd tue of month 09:00"},
		{"second,third wednesday of month 09:00", "2nd,3rd wed of month 09:00"},
		{"thirtyfirst day of month 09:00", "31st day of month 09:00"},
		{"1 business day of the week 09:00", "1st business day of week 09:00"},
		{"first business day of every week 9:00", "1st business day of week 09:00"},
		{"1st mon,wednesday,thu of sep,oct,nov 17:00", "1st mon,wed,thu of sep,oct,nov 17:00"},
		{"1 of january,april,july,october 09:00", "1 of jan,apr,jul,oct 09:00"},
		{"15,1,15 of month 09:00", "1,15 of month 09:00"},
		{"1 of sept 09:00", "1 of sep 09:00"},
		{"every mon of month 09:00", "every mon 09:00"},
		{"every day noon, midnight", "every day 00:00,12:00"},
		{"every day 5:30pm", "every day 17:30"},
		{"every day 9:00 a.m.", "every day 09:00"},
		{"every 3 months on 1st 09:00 starting 2027-01-01", "1 of jan,apr,jul,oct 09:00 starting 2027-01-01"},
		{"every 6 months on last day 18:00 starting 2027-03-01", "last day of mar,sep 18:00 starting 2027-03-01"},
		{"every month on 15th 09:00", "15 of month 09:00"},
		{"  every day   09:00 ;every sat 11:00  ", "every day 09:00; every sat 11:00"},
	} {
		s, err := parseSchedule(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if s.canonical != c.want {
			t.Errorf("%q = %q, want %q", c.in, s.canonical, c.want)
		}
		// The canonical form reads as itself.
		if again, err := parseSchedule(s.canonical); err != nil || again.canonical != s.canonical {
			t.Errorf("%q does not read as itself: %q, %v", s.canonical, again.canonical, err)
		}
	}
}

func TestScheduleWarnings(t *testing.T) {
	j := scheduled(t, "every day 9:00, 17:00")
	if j.Schedule != "every day 09:00,17:00" || j.Warning != "scheduleは、正しい形では「every day 09:00,17:00」です。このままでも動きます。正しい形に書き直してください。" {
		t.Errorf("job = %q, %q", j.Schedule, j.Warning)
	}
	j = scheduled(t, "every day 09:00; every Day 9am")
	if j.Schedule != "every day 09:00" || !strings.Contains(j.Warning, "2つ目の規則「every Day 9am」は、前の規則と同じ意味なので使いません。") {
		t.Errorf("job = %q, %q", j.Schedule, j.Warning)
	}
}

func TestScheduleErrors(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"every day 09:00; every 2 weeks on mon 09:00", "scheduleの2つ目の規則「every 2 weeks on mon 09:00」：何日おきや何週おきの規則には、数え始める日が要ります。「starting 2026-12-07」のように書き足してください"},
		{"1st,3rd tue of month", "scheduleの1つ目の規則「1st,3rd tue of month」：時刻がありません。「1st,3rd tue of month 09:00」のように時刻を書き足してください"},
		{"30 of feb 09:00", "この規則に合う日は、これから1度も来ません。"},
		{"31 of apr,jun 09:00", "この規則に合う日は、これから1度も来ません。"},
		{"6th mon of month 09:00", "1度も来ません"},
		{"8th day of week 09:00", "1度も来ません"},
		{"every 45 seconds", "Laciaの繰り返しは1分単位です。60秒の倍数か、minutesで書いてください"},
		{"every 90 seconds", "1分単位"},
		{"every workday 09:00", "「workday」は、平日（weekday）と営業日（business day）のどちらの意味か決められません"},
		{"every working day 09:00", "どちらの意味か決められません"},
		{"every 2 weeks 09:00 starting 2026-12-07", "曜日を書いてください"},
		{"every 2 days 09:00", "数え始める日が要ります"},
		{"every other day 09:00", "数え始める日が要ります"},
		{"every 月 09:00", "英語の言葉"},
		{"every day 24:00", "00:00から23:59"},
		{"every day 25:00", "00:00から23:59"},
		{"every day 12", "「12」は時刻として読めません"},
		{"every 7 months on 1st 09:00 starting 2027-01-01", "1、2、3、4、6、12"},
		{"every 3 months on 1st 09:00", "数え始める日が要ります"},
		{"every 7 minutes synchronized", "割り切れる間隔"},
		{"every 25 hours", "24時間まで"},
		{"every 6 hours mon,wed,fri", "意味が分かりません"},
		{"every day", "時刻がありません"},
		{"", "規則がありません"},
		{"every day 09:00 starting 2026-13-01", "日付として読めません"},
	} {
		_, err := parseSchedule(c.in)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err = %v, want %q", c.in, err, c.want)
		}
	}
	var j Job
	for _, both := range []string{"schedule: every day 09:00\ndaily: 09:00", "schedule: every day 09:00\nweekdays: Mon", "every: 30m\ndaily: 09:00"} {
		if err := parse("---\n"+both+"\n---\n\n確認します。\n", &j); err == nil || !strings.Contains(err.Error(), "どれか1つ") {
			t.Errorf("%s: %v", both, err)
		}
	}
}

// A definition written before schedule runs by the schedule its fields
// make, and is told to be rewritten.
func TestOldTimings(t *testing.T) {
	for _, c := range []struct{ old, schedule string }{
		{"daily: \"06:00\"", "every day 06:00"},
		{"daily: \"09:00, 17:00\"", "every day 09:00,17:00"},
		{"daily: \"07:00\"\nweekdays: Sat", "every sat 07:00"},
		{"daily: 09:00\nweekdays: Mon, Tue, Wed, Thu, Fri", "every weekday 09:00"},
		{"every: 10m", "every 10 minutes"},
		{"every: 1h", "every hour"},
		{"every: 30m\nweekdays: Wed, Mon", "every 30 minutes on mon,wed"},
	} {
		var j Job
		if err := parse("---\n"+c.old+"\n---\n\n確認します。\n", &j); err != nil || j.Schedule != c.schedule || !strings.Contains(j.Warning, "以前の書き方です") || !strings.Contains(j.Warning, `schedule: "`+c.schedule+`"`) {
			t.Errorf("%s: %q, %q, %v", c.old, j.Schedule, j.Warning, err)
		}
	}
	j := Job{ID: "S1003"}
	if err := parse("---\nid: S1003\nexecution: command\nconversation: side\noutput: none\nevery: 10m\n---\n\n確かめます。\n", &j); err != nil || j.Every != 10*time.Minute || !j.Command {
		t.Errorf("a command routine written with every: %+v, %v", j, err)
	}
}

// A schedule runs by the rules of daily and every: the latest occurrence once,
// a day's time within the grace period, an interval's until the next one.
func TestTickWithSchedule(t *testing.T) {
	root := newRecords(t)
	putDefinition(t, root, "areas/work/routines/S1012/routine.md", "---\nid: S1012\nschedule: every day 09:00,17:00; every 30 minutes from 12:00 to 13:00 on weekdays\n---\n\n確認します。\n")
	var got []string
	skipped := map[string]int{}
	r := &Runner{Root: root, State: stateFile(t, filepath.Join(t.TempDir(), "state", "schedules.json")), Submit: func(id string, job Job) error {
		got = append(got, id)
		skipped[id] = job.Skipped
		return nil
	}}
	step := func(now string) string {
		got = nil
		if err := r.Tick(at(now)); err != nil {
			t.Fatal(err)
		}
		return strings.Join(got, " ")
	}
	for _, c := range []struct{ now, want string }{
		{"2026-12-07 08:59", ""},
		{"2026-12-07 09:00", "sched-S1012-2026-12-07-0900"},
		{"2026-12-07 12:10", "sched-S1012-2026-12-07-1200"},
		{"2026-12-07 12:40", "sched-S1012-2026-12-07-1230"},
		{"2026-12-07 13:05", "sched-S1012-2026-12-07-1300"},
		{"2026-12-07 13:06", ""},
		// Asleep from 13:06 to the next morning: the latest one runs.
		{"2026-12-08 08:00", "sched-S1012-2026-12-07-1700"},
		{"2026-12-08 12:31", "sched-S1012-2026-12-08-1230"},
	} {
		if s := step(c.now); s != c.want {
			t.Errorf("%s: %q, want %q", c.now, s, c.want)
		}
	}
	// 09:00, 12:00 were missed before 12:30.
	if n := skipped["sched-S1012-2026-12-08-1230"]; n != 2 {
		t.Errorf("skipped = %d", n)
	}
	j := scheduled(t, "every day 09:00,17:00; every 30 minutes from 12:00 to 13:00 on weekdays")
	j.Slot, j.Skipped = at("2026-12-08 12:30"), 2
	if got := first(j, 2); !got.Equal(at("2026-12-08 09:00")) {
		t.Errorf("first = %s", got)
	}
}
