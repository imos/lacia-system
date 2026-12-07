package task

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/imos/lacia-system/internal/mdlink"
	"github.com/imos/lacia-system/internal/words"
)

// proseLines excludes fenced examples from document checks.
func proseLines(body string) []string {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	fenced := false
	for i, line := range lines {
		if mdlink.Fence(line) {
			fenced = !fenced
			lines[i] = ""
			continue
		}
		if fenced {
			lines[i] = ""
		}
	}
	return lines
}

// LintContent checks the words and the length of the sections. The spaces
// beside Japanese are closed when the text is saved (WriteDoc, PutFile).
func LintContent(body string) []Warning {
	out := wordWarnings(body)
	summary := strings.Join(proseLines(Section(body, "ひとことで")), "\n")
	if strings.Count(summary, "。")+strings.Count(summary, "！")+strings.Count(summary, "？") > 3 {
		out = append(out, Warning{0, "「ひとことで」が3文を超えています。詳しい内容は「いまの状況」へ移してください。"})
	}
	reason := strings.Join(proseLines(Section(body, "このタスクを作ったわけ")), "\n")
	if strings.Count(reason, "。")+strings.Count(reason, "！")+strings.Count(reason, "？") > 5 {
		out = append(out, Warning{0, "「このタスクを作ったわけ」が5文を超えています。きっかけと解決したい困りごとを1〜5文で書き、細かな前提は notes.md に、経過は履歴へ移してください。"})
	}
	next := strings.TrimSpace(Section(body, "次にすること"))
	first, _, _ := strings.Cut(next, "\n\n")
	if utf8.RuneCountInString(strings.ReplaceAll(first, "\n", "")) > 140 {
		out = append(out, Warning{0, "「次にすること」の最初の段落が140字を超えています。一覧では途中で切れます。"})
	}
	return out
}

// LintNotesFile reads optional notes; it never writes or rejects them.
func LintNotesFile(path string) []Warning {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return LintNotes(string(data))
}

// LintNotes returns advisory warnings for notes.md: its first two headings,
// its length, the spacing and the words.
func LintNotes(body string) []Warning {
	out := wordWarnings(body)
	var headings []string
	for _, line := range proseLines(body) {
		if strings.HasPrefix(line, "## ") {
			headings = append(headings, strings.TrimPrefix(line, "## "))
		}
	}
	if len(headings) < 2 || headings[0] != "ここまでできたら完了" || headings[1] != "してよいことと、お尋ねすること" {
		out = append(out, Warning{0, "先頭の2つの見出しは「ここまでできたら完了」「してよいことと、お尋ねすること」にしてください。"})
	}
	if len(strings.Split(strings.TrimRight(body, "\n"), "\n")) > 60 {
		out = append(out, Warning{0, "補足が60行を超えています。詳しい内容は成果物へ移してください。"})
	}
	return out
}

// wordsRoot is the repository whose list of words is used (SetOwner).
var wordsRoot string

// wordWarnings points at the words that are always replaced. The ones that
// need a reading first (words.Term.Replace is false) often stay, so they are
// told only to the writer, by the command that saves the text.
func wordWarnings(body string) []Warning {
	terms, err := words.Load(wordsRoot)
	if err != nil {
		return []Warning{{0, err.Error()}}
	}
	var out []Warning
	for _, hit := range words.Find(words.Of(terms, true), body) {
		out = append(out, Warning{hit.Line, hit.Term.Word + "は聞きなじみのない言葉です。" + hit.Term.Advice() + "。"})
	}
	return out
}
