package task

import (
	"fmt"
	"strings"
	"testing"
)

func TestContentAdviceBoundaries(t *testing.T) {
	for _, count := range []int{140, 141} {
		body := "## ひとことで\n\n1文です。2文です。3文です。\n\n## 次にすること\n\n" + strings.Repeat("あ", count) + "\n"
		if got := LintContent(body); len(got) != count-140 {
			t.Fatalf("%d characters: %v", count, got)
		}
	}
	if got := LintContent("## ひとことで\n\n1。2。3。4。\n"); len(got) != 1 {
		t.Fatalf("warnings=%v", got)
	}
}

func TestNotesAdvice(t *testing.T) {
	for source, want := range map[string]string{
		"# 補足\n\n## 今回 2026-11-24\n":         "先頭",
		"# 補足\n" + strings.Repeat("行\n", 60): "60行",
	} {
		if got := LintNotes(source); !strings.Contains(fmt.Sprint(got), want) {
			t.Errorf("%q: %v", want, got)
		}
	}
	good := "# 補足\n\n## ここまでできたら完了\n\n## してよいことと、お尋ねすること\n\n### 2026-11-24\n"
	if got := LintNotes(good); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestContentAdviceDoesNotBlockSave(t *testing.T) {
	s := newLayoutStore(t)
	task, _ := s.Create(NewTask{Area: "work", Title: "助言"})
	body := "## ひとことで\n\n1。2。3。4。\n\n## 次にすること\n\n" + strings.Repeat("あ", 141) + "\n"
	if len(Lint(body)) < 2 {
		t.Fatal("missing advice")
	}
	if _, err := s.WriteDoc(task.ID, TaskFile, body, "test"); err != nil {
		t.Fatal(err)
	}
	notes := "# 補足\n\n## 今回 2026-11-24\n\n" + strings.Repeat("行\n", 61)
	if _, err := s.WriteDoc(task.ID, NotesFile, notes, "test"); err != nil {
		t.Fatal(err)
	}
}
