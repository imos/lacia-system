// Package schedule runs definitions from the record repository at the right
// times. One job is one file, however often it runs.
package schedule

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/imos/lacia-system/internal/caller"
	"github.com/imos/lacia-system/internal/login"
	"github.com/imos/lacia-system/internal/request"
	"github.com/imos/lacia-system/internal/task"
)

// Job is a fixed-ID routine definition.
type Job struct {
	ID          string   // stable S-series identity
	Area        string   // optional display grouping
	Output      string   // matters, task, or none
	CheckResult bool     // require an explicit structured coverage report
	CheckScopes []string // expected scopes, captured with each execution
	LegacyName  string   // old slug; keeps queued request IDs and boundaries stable
	MattersTask string   // another routine whose task collects this routine's matters
	Path        string   // repository-relative definition path
	Profile     string   // machine-local execution profile; empty preserves existing behavior
	To          string   // destination; omitted for the server default
	Name        string
	Title       string
	// Every is the interval of a schedule that is one plain interval rule,
	// such as "every 10 minutes": a command routine runs by it.
	Every time.Duration
	// Schedule is the canonical text of the rules the job runs by.
	Schedule string
	// Warning tells that schedule is not written in its canonical form, or
	// repeats a rule. The job still runs.
	Warning  string
	daysOff  map[string]bool // days off besides holidays, from the records
	Task     string          // the task the job belongs to; it stops when the task is closed
	location *time.Location
	Side     bool   // use the side conversation, not the main one
	Command  bool   `json:",omitempty"` // run the command configured for this routine on the server
	Builtin  bool   `json:",omitempty"` // run the work the server itself has for this routine, without a conversation
	ReplyTo  string // where the result goes: "chat" or "discord:<channel>"
	Enabled  bool
	Prompt   string
	Err      string // why the definition cannot be used
	// Late is set on a job handed to Submit when it runs well after its
	// time: a note for the prompt, saying when it was due and what it
	// stands for.
	Late string
	// Slot is the occurrence a job handed to Submit stands for, and Skipped
	// is how many occurrences before it never ran. The run log uses both.
	Slot    time.Time
	Skipped int

	ExplicitMatters bool `json:",omitempty"` // review policy captured at enqueue
}

func (j Job) zone() *time.Location {
	if j.location == nil {
		return task.JST
	}
	return j.location
}

// When describes the timing in Japanese.
func (j Job) When() string {
	if rules := j.plan(); len(rules) > 0 {
		var parts []string
		for _, r := range rules {
			parts = append(parts, r.Japanese())
		}
		return strings.Join(parts, "、")
	}
	return "未設定"
}

var (
	namePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

// Load reads every definition. A broken file becomes a Job with Err set, so
// the problem is visible instead of the job silently not running.
func Load(root string) []Job {
	cfg, err := task.LoadConfig(root)
	if err != nil {
		return []Job{{Err: err.Error()}}
	}
	return loadIn(root, cfg, cfg.Location())
}

// LoadIn reads the definitions using a repository's already resolved zone.
func LoadIn(root string, loc *time.Location) []Job {
	cfg, err := task.LoadConfig(root)
	if err != nil {
		return []Job{{Err: err.Error()}}
	}
	return loadIn(root, cfg, loc)
}

func loadIn(root string, cfg task.Config, loc *time.Location) []Job {
	var jobs []Job
	ids := map[string]int{}
	aliases := map[string]int{}
	used, _ := placed(root, cfg)
	off, offErr := daysOff(cfg.BusinessDaysOff)
	for _, p := range used {
		id, area := p.id, p.area
		if id == task.NightRoutineID {
			continue
		}
		job := Job{Name: id, ID: id, Enabled: true, location: loc, Path: p.path, daysOff: off}
		layers, err := p.read(root, cfg)
		if err == nil {
			err = parse(layers.merged().String(), &job)
		}
		if err == nil && offErr != nil && job.usesBusinessDays() {
			err = offErr
		}
		if err == nil && !task.ValidRoutineID(id) {
			err = fmt.Errorf("定期タスクのディレクトリー名には、Sで始まる定期タスクのIDを使ってください")
		}
		if err == nil && area == task.SystemArea && !slices.Contains(cfg.Areas, area) && !task.SystemRoutineID(id) {
			err = fmt.Errorf("領域%qには、付属の定期タスク（S0001からS0999）だけを置けます。ほかの領域へ移してください", area)
		}
		if job.Area != "" && job.Area != area {
			err = fmt.Errorf("area %qが定期タスクの領域%qと一致しません", job.Area, area)
		}
		job.Area = area
		if previous, exists := ids[id]; exists {
			err = fmt.Errorf("定期タスクID %sが重複しています", id)
			jobs[previous].Err, jobs[previous].Enabled = err.Error(), false
		} else {
			ids[id] = len(jobs)
		}
		if job.LegacyName != "" {
			if previous, exists := aliases[job.LegacyName]; exists {
				err = fmt.Errorf("legacy_name %qが重複しています", job.LegacyName)
				jobs[previous].Err, jobs[previous].Enabled = err.Error(), false
			} else {
				aliases[job.LegacyName] = len(jobs)
			}
		}
		if err != nil {
			job.Err, job.Enabled = err.Error(), false
		}
		jobs = append(jobs, job)
	}
	for alias, index := range aliases {
		if current, exists := ids[alias]; exists {
			err := fmt.Sprintf("legacy_name %qが現行の定期タスクIDと重複しています", alias)
			jobs[index].Err, jobs[index].Enabled = err, false
			jobs[current].Err, jobs[current].Enabled = err, false
		}
	}
	// A collecting routine must be a real routine that keeps its own matters:
	// a chain would leave the matters in a task nobody was pointed to.
	for i := range jobs {
		target := jobs[i].MattersTask
		if target == "" || jobs[i].Err != "" {
			continue
		}
		at, exists := ids[target]
		switch {
		case !exists:
			jobs[i].Err = fmt.Sprintf("matters_taskの定期タスク%sが見つかりません", target)
		case jobs[at].MattersTask != "":
			jobs[i].Err = fmt.Sprintf("matters_taskの定期タスク%sは、さらに別の定期タスク（%s）へ用件を集めています。集める先には、matters_taskを書いていない定期タスクを指定してください", target, jobs[at].MattersTask)
		default:
			continue
		}
		jobs[i].Enabled = false
	}
	return jobs
}

// daysOff reads business_days_off of the records.
func daysOff(dates []string) (map[string]bool, error) {
	off := map[string]bool{}
	for _, d := range dates {
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			return nil, fmt.Errorf("記録の設定のbusiness_days_offにある%qは、2027-08-13のように日付で書いてください", d)
		}
		off[d] = true
	}
	return off, nil
}

// ValidLegacyName accepts the name a routine had before: the name of a
// definition in schedules/, or an older routine ID.
func ValidLegacyName(name string) bool {
	return task.ValidRoutineID(name) || namePattern.MatchString(name)
}

// Resolve finds a definition by its stable ID or historical slug.
func Resolve(root, name string) (Job, bool) {
	for _, job := range Load(root) {
		if job.Name == name || job.LegacyName != "" && job.LegacyName == name {
			return job, true
		}
	}
	return Job{}, false
}

// ResolveWait accepts an empty value to clear a wait or resolves a routine,
// also by its former name, to the ID used in its execution history.
func ResolveWait(root, value string) (string, error) {
	if strings.EqualFold(value, task.NightRoutineID) {
		return task.NightRoutineID, nil
	}
	name := strings.TrimSpace(value)
	if name == "" {
		return "", nil
	}
	if job, ok := Resolve(root, name); ok && task.ValidRoutineID(job.Name) {
		return job.Name, nil
	}
	return "", fmt.Errorf("%qという定期タスクは見つかりません。定期タスクのIDを指定してください", name)
}

func parse(src string, job *Job) error {
	doc, err := task.ParseDoc(src)
	if err != nil {
		return err
	}
	job.Title, job.Prompt = doc.Get("title"), strings.TrimSpace(doc.Body)
	job.Area, job.Output, job.LegacyName = doc.Get("area"), doc.Get("output"), doc.Get("legacy_name")
	switch doc.Get("check_result") {
	case "true":
		job.CheckResult = true
	case "", "false":
	default:
		return fmt.Errorf("check_resultはtrueかfalseを指定してください")
	}
	if job.LegacyName != "" && !ValidLegacyName(job.LegacyName) {
		return fmt.Errorf("legacy_nameには旧予約の名前か旧IDを指定してください")
	}
	if job.ID != "" && doc.Get("id") != job.ID {
		return fmt.Errorf("idはディレクトリー名%sとそろえてください", job.ID)
	}
	switch job.Output {
	case "":
		if job.ID != "" {
			job.Output = "matters"
		}
	case "matters", "task", "none":
	default:
		return fmt.Errorf("outputはmatters、task、noneのどれかです")
	}
	if value := doc.Get("matters_task"); value != "" {
		switch {
		case !task.ValidRoutineID(value):
			return fmt.Errorf("matters_taskには用件を集める先の定期タスクのIDを指定してください")
		case value == job.ID:
			return fmt.Errorf("matters_taskに、この定期タスク自身は指定できません。自分のタスクへ集めるときは、項目を省いてください")
		case job.Output != "matters":
			return fmt.Errorf("matters_taskはoutput: mattersの定期タスクで使えます")
		}
		job.MattersTask = value
	}
	if value := doc.Get("check_scopes"); value != "" {
		if !job.CheckResult {
			return fmt.Errorf("check_scopesを使うときはcheck_result: trueを指定してください")
		}
		seen := map[string]bool{}
		for _, scope := range strings.Split(value, ",") {
			scope = strings.TrimSpace(scope)
			if scope == "" || len(scope) > 1024 || seen[scope] {
				return fmt.Errorf("check_scopesには重複しない確認範囲を指定してください")
			}
			seen[scope] = true
			job.CheckScopes = append(job.CheckScopes, scope)
		}
		if len(job.CheckScopes) > 500 {
			return fmt.Errorf("check_scopesが多すぎます")
		}
	}

	if err := parseTimings(doc, job); err != nil {
		return err
	}
	switch doc.Get("conversation") {
	case "", "main":
	case "side":
		job.Side = true
	default:
		return fmt.Errorf("conversationはmainかsideです")
	}
	if doc.Has("target") {
		return fmt.Errorf("予約のtargetは廃止しました。toに場所か「場所-種類」を指定してください")
	}
	job.Profile = doc.Get("profile")
	if job.Profile != "" && !login.ValidExecutionProfile(job.Profile) {
		return fmt.Errorf("profileは端末に登録した名前で指定してください")
	}
	job.To = doc.Get("to")
	if _, err := caller.ParseDestination(job.To); err != nil {
		return err
	}
	job.ReplyTo = doc.Get("reply")
	if request.Posts(job.ReplyTo) && !strings.HasPrefix(job.ReplyTo, "discord:") {
		return fmt.Errorf("reply %qにはchatかdiscord:<チャンネルのID>を指定してください", job.ReplyTo)
	}
	switch doc.Get("execution") {
	case "", "conversation":
	case "command":
		if job.ID == "" || job.Every == 0 || !job.Side || job.To != "" || job.Profile != "" || job.CheckResult || job.Output != "none" {
			return fmt.Errorf("execution: commandには、固定ID、schedule: \"every 10 minutes\"のような間隔、conversation: side、output: noneを指定してください。to、profile、check_resultは使えません")
		}
		job.Command = true
	case "builtin":
		// The work is lacia's own: it runs here or on the device of to, and
		// under no profile.
		if !task.SystemRoutineID(job.ID) || !job.Side || job.Profile != "" {
			return fmt.Errorf("execution: builtinは、付属の定期タスクで使います。conversation: sideを指定してください。profileは使えません")
		}
		job.Builtin = true
	default:
		return fmt.Errorf("executionにはconversation、command、builtinのどれかを指定してください")
	}
	job.Task = doc.Get("task")
	if job.Task != "" && !task.ValidID(job.Task) {
		return fmt.Errorf("task %qはタスクのIDで指定してください", job.Task)
	}
	switch doc.Get("enabled") {
	case "", "true":
	case "false":
		job.Enabled = false
	default:
		return fmt.Errorf("enabledはtrueかfalseです")
	}
	if job.Prompt == "" {
		return fmt.Errorf("依頼の文章がありません")
	}
	return nil
}

// oldTimings are how the time was written before schedule. A definition
// that still has them is read as the schedule they make, and is told to be
// rewritten, so that a routine not yet rewritten keeps running.
var oldTimings = []string{"every", "daily", "weekdays"}

// oldSchedule is the schedule that every, daily and weekdays make.
func oldSchedule(doc task.Doc) string {
	days := strings.ToLower(strings.ReplaceAll(doc.Get("weekdays"), " ", ""))
	if every := doc.Get("every"); every != "" {
		if days != "" {
			return "every " + every + " on " + days
		}
		return "every " + every
	}
	if days == "" {
		days = "day"
	}
	return "every " + days + " " + strings.ReplaceAll(doc.Get("daily"), " ", "")
}

// parseTimings reads schedule.
func parseTimings(doc task.Doc, job *Job) error {
	// A job that runs once is not a schedule: it is a task that Lacia
	// begins at a time (resume_on or review_at, with on_ready).
	if doc.Get("at") != "" {
		return fmt.Errorf("1回だけの仕事にはatを使えません。タスクに着手する日時を設定し、lacia task field <ID> on_ready startを実行してください")
	}
	v := doc.Get("schedule")
	old := slices.DeleteFunc(slices.Clone(oldTimings), func(key string) bool { return doc.Get(key) == "" })
	switch {
	case len(old) > 0 && (v != "" || doc.Get("every") != "" && doc.Get("daily") != ""):
		return fmt.Errorf("schedule、every、dailyのどれか1つを書いてください。every、daily、weekdaysは以前の書き方なので、scheduleの1行にまとめてください")
	case len(old) > 0:
		v = oldSchedule(doc)
	case v == "":
		return fmt.Errorf("実行する時刻を、scheduleに書いてください")
	}
	parsed, err := parseSchedule(v)
	if err != nil {
		return err
	}
	job.Schedule = parsed.canonical
	if r := parsed.rules; len(r) == 1 && r[0].form == formInterval && !r[0].ranged && r[0].days == (days{}) {
		job.Every = r[0].step
	}
	warnings := parsed.duplicates
	switch {
	case len(old) > 0:
		job.Warning = fmt.Sprintf("%sは以前の書き方です。いまは読み替えて動かしていますが、schedule: \"%s\"の1行に書き直してください。", strings.Join(old, "、"), parsed.canonical)
	case parsed.canonical != v:
		warnings = append(warnings, fmt.Sprintf("scheduleは、正しい形では「%s」です。このままでも動きます。", parsed.canonical))
		fallthrough
	case len(warnings) > 0:
		job.Warning = strings.Join(warnings, "") + "正しい形に書き直してください。"
	}
	return nil
}

// due returns the occurrence that should run at now, and whether there is
// one. A job runs at most once per occurrence. Occurrences missed while the
// server was not running, such as during sleep or a restart, are not
// replayed one by one: only the latest one runs, once the server is back.
// since is when the server last looked; an occurrence it slept through runs
// however late it is. Without that, a daily job more than grace late is
// skipped, so that a job newly written with a time in the past does not
// start at once.
func (j Job) due(now, since time.Time, grace time.Duration) (time.Time, bool) {
	now = now.In(j.zone())
	if !j.Enabled {
		return time.Time{}, false
	}
	floor := now.Add(-48 * time.Hour)
	if !since.IsZero() && since.Before(floor) {
		floor = since.Add(-time.Nanosecond)
	}
	at := j.upTo(now, floor)
	if at.IsZero() {
		return at, false
	}
	missed := !since.IsZero() && at.After(since)
	today := date(at) == date(now)
	if j.interval(at) {
		return at, missed || today
	}
	return at, missed || today && now.Sub(at) <= grace
}

const slotLayout = "2006-01-02T15:04"

// skipped counts the occurrences between last, the one that ran before, and
// at that never ran.
func (j Job) skipped(at time.Time, last string) int {
	prev, err := time.ParseInLocation(slotLayout, last, j.zone())
	if err != nil || !at.After(prev) {
		return 0
	}
	return len(j.between(prev, at))
}

// lateNote tells a job that runs well after its time what happened, so that
// it can fit what it does to the hour it actually runs at. last is the
// occurrence that ran before this one.
func (j Job) lateNote(at, now time.Time, last string) string {
	late := now.Sub(at)
	skipped := j.skipped(at, last)
	// An interval job is always a little into its slot; that is not late.
	interval := j.interval(at)
	if (interval || late < 30*time.Minute) && skipped <= 0 {
		return ""
	}
	note := "\n\n## 遅れて実行しています\n\n"
	if late >= 30*time.Minute && !interval {
		note += fmt.Sprintf("この回の予定は%sでした。いまは%sです。", at.Format("1月2日15:04"), now.In(j.zone()).Format("1月2日15:04"))
	}
	if skipped > 0 {
		note += fmt.Sprintf("予定どおりに実行できなかった%d回分は今回にまとめ、個別にはやり直しません。", skipped)
	}
	return note + "この時刻に相手が必要としていることを考えてください。いまから行っても役に立たない回は見送り、そのことだけを短く書いてください。\n"
}

// Runner starts the jobs that are due.
type Runner struct {
	Root       string // task repository
	Location   *time.Location
	TaskClosed func(string) bool
	State      StateFile     // remembers the last slot of each job
	Grace      time.Duration // how late a daily job may still run
	// Submit queues one occurrence. id is stable for the slot, so a
	// repeated submit is harmless.
	Submit func(id string, job Job) error
	Check  func([]Job) []Job

	mu   sync.Mutex
	last map[string]string
	// seen is when Tick last ran, kept in the state file under tickKey.
	seen time.Time
}

// tickKey is not a job: it keeps the time of the last look.
const tickKey = "_tick"

// Last returns the slot each job last ran in.
func (r *Runner) Last() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	out := map[string]string{}
	for k, v := range r.last {
		if k != tickKey {
			out[k] = v
		}
	}
	return out
}

func (r *Runner) load() {
	if r.last != nil {
		return
	}
	r.last = map[string]string{}
	if data, err := r.State.read(); err == nil {
		json.Unmarshal(data, &r.last)
	}
	r.seen, _ = time.Parse(time.RFC3339, r.last[tickKey])
}

// Tick submits every job whose latest occurrence has not run yet.
func (r *Runner) Tick(now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	grace := r.Grace
	if grace == 0 {
		grace = 6 * time.Hour
	}
	changed := false
	var firstErr error
	jobs := Load(r.Root)
	if r.Location != nil {
		jobs = LoadIn(r.Root, r.Location)
	}
	if r.Check != nil {
		jobs = r.Check(jobs)
	}
	for _, job := range jobs {
		if job.Task != "" && r.TaskClosed != nil && r.TaskClosed(job.Task) {
			continue
		}
		if job.ID != "" && !job.Enabled && job.Err == "" {
			at, _ := withEnabled(job).due(now, r.seen, grace)
			if !at.IsZero() {
				slot := at.Format(slotLayout)
				if max(r.last[job.Name], r.last[job.OccurrenceName()]) < slot {
					r.last[job.Name], r.last[job.OccurrenceName()], changed = slot, slot, true
				}
			}
			continue
		}
		at, ok := job.due(now, r.seen, grace)
		slot := at.Format(slotLayout)
		previous := max(r.last[job.Name], r.last[job.OccurrenceName()])
		if !ok || previous >= slot {
			continue
		}
		id := requestID(job.OccurrenceName(), slot)
		job.Late = job.lateNote(at, now, previous)
		job.Slot, job.Skipped = at, job.skipped(at, previous)
		if err := r.Submit(id, job); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", job.Name, err)
			}
			continue
		}
		r.last[job.Name], r.last[job.OccurrenceName()], changed = slot, slot, true
	}
	// The time of this look is written about once a minute: it only has to
	// tell a sleep of hours from a server that kept running.
	if changed || now.Sub(r.seen) >= time.Minute {
		r.seen = now
		r.last[tickKey] = now.UTC().Format(time.RFC3339)
		data, _ := json.MarshalIndent(r.last, "", "  ")
		if err := r.State.Dir.WriteFileNoSync(r.State.Name, append(data, '\n'), 0o600); err != nil {
			return err
		}
	}
	return firstErr
}

func requestID(name, slot string) string {
	return "sched-" + name + "-" + strings.NewReplacer(":", "", "T", "-").Replace(slot)
}

// situationLimit keeps a runaway situation file from crowding out the job.
const situationLimit = 3000

var weekdays = [...]string{"日", "月", "火", "水", "木", "金", "土"}

// Situation is appended to the prompt of every scheduled job. A job runs in
// a conversation that has not seen what people or the owner said, and
// its definition assumes an ordinary day. The file at rel (a short document
// the main conversation keeps) tells it when the day is not ordinary, so it
// can serve the purpose of the job instead of its letter.
func Situation(root, rel string, now time.Time) string {
	cfg, _ := task.LoadConfig(root)
	return SituationIn(root, rel, now, cfg.Location())
}

var situationPeriod = regexp.MustCompile(`^\s*-\s+(\d{4}-\d{2}-\d{2})\s*[〜～]\s*(\d{4}-\d{2}-\d{2})(?:\s|[：:]|$)`)

// SituationIn uses the time zone of the repository that owns the request.
func SituationIn(root, rel string, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = task.JST
	}
	now = now.In(loc)
	var b strings.Builder
	b.WriteString("\n\n---\n\nここからは、きょうの日付と「いまの状況」です。\n\n")
	fmt.Fprintf(&b, "きょうは%s（%s）です。\n\n", now.Format("2006-01-02"), weekdays[now.Weekday()])
	text := ""
	if rel != "" {
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		today := now.Format(time.DateOnly)
		var lines []string
		for _, line := range strings.Split(string(data), "\n") {
			period := situationPeriod.FindStringSubmatch(line)
			if period != nil && period[2] < today {
				start, startErr := time.Parse(time.DateOnly, period[1])
				end, endErr := time.Parse(time.DateOnly, period[2])
				if startErr == nil && endErr == nil && !end.Before(start) {
					continue
				}
			}
			lines = append(lines, line)
		}
		text = strings.TrimSpace(strings.Join(lines, "\n"))
	}
	if text == "" {
		b.WriteString("ふだんと違う状況について、ここに添えられる記録はありません。\n\n")
	} else {
		if r := []rune(text); len(r) > situationLimit {
			text = string(r[:situationLimit]) + "\n（長いので、ここで切りました。続きは `" + rel + "` にあります。）"
		}
		fmt.Fprintf(&b, "`%s`の内容：\n\n%s\n\n", rel, text)
	}
	b.WriteString("この仕事はだれのためか、その方がきょう何を必要としているかを確かめてください。すでに終わった期間の記述は、判断に使わないでください。状況がふだんと違うときは、`AGENTS.md`が案内する「目の前の状況に合わせる」に従って仕事の内容を調整し、変えた点と理由を報告に1行で添えてください。")
	return b.String()
}
