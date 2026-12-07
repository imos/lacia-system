package task

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/imos/lacia-system/internal/mdlink"
)

// Warning points at wording in task.md that tends to be hard for a person
// to read. Warnings are advice for the writer; they never block a save.
type Warning struct {
	Line    int
	Message string
}

func (w Warning) String() string {
	if w.Line == 0 {
		return w.Message
	}
	return fmt.Sprintf("%d行目: %s", w.Line, w.Message)
}

// The sizes at which task.md should shed what is settled into notes.md or
// artifacts. What is still open is never cut down to fit them.
const (
	MaxBodyRunes   = 2500
	MaxReportRunes = 600
	MaxReportItems = 5
	MaxCheckItems  = 10
	MaxMaterials   = 10
)

// Lint checks the body of a task.md for lengths, the places of items, the
// spacing and the words to replace. How the sentences read is left to the
// writing rules (lacia rules writing).
func Lint(body string) []Warning {
	return append(LintContent(body), bodyWarnings(body)...)
}

// bodyWarnings look at how the body has grown over its rounds.
func bodyWarnings(body string) []Warning {
	var out []Warning
	add := func(format string, args ...any) {
		out = append(out, Warning{0, fmt.Sprintf(format, args...)})
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(body)); n > MaxBodyRunes {
		add("本文が%d字あります。目安は%d字です。済んだことの詳しい内容を、notes.md か成果物へ移してください。片づいていないことは、減らさないでください。", n, MaxBodyRunes)
	}
	report := Section(body, reportSection)
	items := 0
	for _, line := range proseLines(report) {
		if strings.HasPrefix(line, "- ") {
			items++
		}
	}
	if n := utf8.RuneCountInString(report); n > MaxReportRunes || items > MaxReportItems {
		add("「今回したこと」が%d字、箇条書き%d件あります。目安は%d字、%d件です。この回のことだけを書き、詳しい結果は成果物に書いてください。", n, items, MaxReportRunes, MaxReportItems)
	}
	if checks := checkItems(body); len(checks) > MaxCheckItems {
		add("チェックリストが%d項目あります。目安は%d項目です。印の付いた項目を、「済んでいること」の1行にまとめてください。印の付いていない項目は、減らさないでください。", len(checks), MaxCheckItems)
	}
	if item := misplacedItem(body); item != "" {
		add("チェックリストの「%s」が、「いまの状況」の「残っていること」の外にあります。「いまの状況」の中に「**残っていること**」の小見出しを置き、その下へ移してください。「次にすること」には書きません。", item)
	}
	lists := 0
	for _, line := range proseLines(Section(body, "次にすること")) {
		if strings.HasPrefix(line, "1. ") {
			lists++
		}
	}
	if lists > 1 {
		add("「次にすること」に、番号付きの一覧が%dつあります。番号でお返事をいただけるように、1つだけにしてください。", lists)
	}
	materials := 0
	for _, line := range proseLines(Section(body, "いまの資料")) {
		materials += len(mdlink.Find(line))
	}
	if materials > MaxMaterials {
		add("「いまの資料」のリンク数が%d個を超えています。古い資料へのリンクが残っていないか確かめてください。", MaxMaterials)
	}
	return out
}

// allowedHeadings are the headings a task.md may use. Anything longer
// belongs in notes.md.
var allowedHeadings = map[string]bool{"ひとことで": true, "このタスクを作ったわけ": true, "次にすること": true, "今回したこと": true, "いまの状況": true, "いまの資料": true}

func Body(summary, next string) string {
	return "## ひとことで\n\n" + summary + "\n\n## 次にすること\n\n" + next + "\n"
}

// Placeholder is what `lacia task new` writes where text is still missing.
const Placeholder = "（まだ書かれていません）"

// Check looks at the shape of a task: the sections task.md must have, and
// files that do not belong in the task directory. It complements Lint,
// which looks at the lengths.
func Check(t Task, files []string) []Warning {
	out := ShapeProblems(t)
	if t.Status != Todo && strings.Contains(t.Body, Placeholder) {
		out = append(out, Warning{0, "「" + Placeholder + "」が残っています。着手したら、「ひとことで」と「次にすること」を書いてください。作業が2つ以上あれば、「いまの状況」の「残っていること」にチェックリストを書きます。"})
	}
	if t.Status == Review && !namesReviewer(Section(t.Body, "次にすること")) {
		out = append(out, Warning{0, "確認待ちです。「次にすること」に、確認する方の名前と、その方に見ていただきたい内容を書いてください。"})
	}
	// A routine's directory also holds its definition, procedures and runs;
	// lacia doctor checks what may be there.
	if t.Routine {
		files = nil
	}
	for _, f := range files {
		switch {
		case f == "task.md", f == "notes.md", f == HistoryFile, strings.HasPrefix(f, "artifacts/"), strings.HasPrefix(f, "files/"):
		default:
			out = append(out, Warning{0, fmt.Sprintf("%s は、タスクのディレクトリーに置くファイルではありません。見ていただくものは artifacts/ か files/ に、作業用のものはGitに入れない local/ に置いてください。", f)})
		}
	}
	return out
}

// ShapeProblems lists what breaks the shape of a task.md: headings it may
// not use, and the sections it must have. A direct write (Store.WriteDoc)
// refuses a body with any of these, since pages and other conversations
// read the task by its sections; everything else Check and Lint find is
// advice.
func ShapeProblems(t Task) []Warning {
	var out []Warning
	seen := map[string]bool{}
	previous := ""
	fenced := false
	for i, line := range strings.Split(t.Body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if fenced || !strings.HasPrefix(line, "#") {
			continue
		}
		name := strings.TrimSpace(strings.TrimLeft(line, "#"))
		switch {
		case !strings.HasPrefix(line, "## "):
			out = append(out, Warning{i + 1, fmt.Sprintf("見出し「%s」の書式が違います。task.md の見出しは「## 」で始めてください。", name)})
		case !allowedHeadings[name]:
			out = append(out, Warning{i + 1, fmt.Sprintf("「%s」という見出しは task.md では使いません。背景や条件は notes.md に、経過は lacia task note で履歴に書いてください。", name)})
		case seen[name]:
			out = append(out, Warning{i + 1, fmt.Sprintf("見出し「%s」が2回あります。", name)})
		case name == "このタスクを作ったわけ" && (previous != "ひとことで" || seen["次にすること"]):
			out = append(out, Warning{i + 1, "「このタスクを作ったわけ」は、「ひとことで」の直後、「次にすること」の前に置いてください。"})
		}
		seen[name] = true
		previous = name
	}
	// A task written before 「ひとことで」 has only the state; either says
	// what the task is.
	if !seen["いまの状況"] && !seen["ひとことで"] {
		out = append(out, Warning{0, "「## ひとことで」がありません。"})
	}
	if !t.Status.Closed() && !seen["次にすること"] {
		out = append(out, Warning{0, "「## 次にすること」がありません。だれが次に何をするのかを書いてください。"})
	}
	return out
}

func namesReviewer(text string) bool {
	names := reviewers
	if names == nil {
		names = []string{OwnerName}
	}
	for _, name := range names {
		if strings.Contains(text, name) {
			return true
		}
	}
	return false
}
