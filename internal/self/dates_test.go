package self

import (
	"context"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/task"
)

func TestStamp(t *testing.T) {
	previous := "- [2026-11-10] 変わらない項目です。\n- [2026-11-12] 変わる項目です。"
	peer := "- [2026-11-08] 変わらない項目です。\n* [2026-11-09] 相手から来た項目です。"
	// The model moved one day, dropped another and wrote a new item.
	next := "# わたしのこと\n\n- [2026-11-16] 変わらない項目です。\n- 変わる項目です。少し足しました。\n* 相手から来た項目です。\n- 新しい項目です。\n本文の行です。"
	got := stamp(next, "2026-11-17", previous, peer)
	want := "# わたしのこと\n\n- [2026-11-08] 変わらない項目です。\n- [2026-11-17] 変わる項目です。少し足しました。\n* [2026-11-09] 相手から来た項目です。\n- [2026-11-17] 新しい項目です。\n本文の行です。"
	if got != want {
		t.Errorf("stamp =\n%s", got)
	}
	if StripDates(got) != StripDates(next) || strings.Contains(StripDates(got), "[2026") {
		t.Errorf("StripDates =\n%s", StripDates(got))
	}
}

func TestImprovements(t *testing.T) {
	k := keeper(t)
	out := answer(first, "変えていません。") + `<仕組みで直せそうなこと>
- 題名: 家族との場で書き留めのきっかけを作る
  もとになった項目: 昼のあいだに書き留めてみたい、という項目です。
  理由：何晩も続けて書き留めが残っていません。
  直し方の見当: 会話の始めの決まりに1行足します。
- 題名: 2つめの候補
- 題名: 3つめの候補
</仕組みで直せそうなこと>
`
	if got := parseImprovements(answer(first, "") + "<仕組みで直せそうなこと>\nなし\n</仕組みで直せそうなこと>"); len(got) != 0 {
		t.Errorf("none = %+v", got)
	}
	// Off unless the profile asks for it.
	k.Think = func(context.Context, string) (string, error) { return out, nil }
	k.AddNote(Note{Text: "気づいたことです。"})
	k.Sleep(context.Background(), false)
	if rule, output := k.improvePrompt(); rule+output != "" {
		t.Error("the rule was given without the setting")
	}
	if got := k.prompt(k.now(), first, nil, nil, "", false, ""); strings.Contains(got, "仕組みで直せそうなこと") || strings.Contains(got, "{{IMPROVE") {
		t.Error("the prompt asks for candidates without the setting")
	}

	var notices []string
	k.ImproveTell = func(notice, text string) error { notices = append(notices, text); return nil }
	k.AddNote(Note{Text: "気づいたことです。"})
	if night, _ := k.Sleep(context.Background(), false); !night.Accepted {
		t.Fatalf("night = %+v", night)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "## 家族との場で書き留めのきっかけを作る") || !strings.Contains(notices[0], "仕組みで直せると考えた理由: 何晩も続けて書き留めが残っていません。") ||
		!strings.Contains(notices[0], "## 2つめの候補") || strings.Contains(notices[0], "3つめの候補") ||
		!strings.Contains(notices[0], "確認待ちにして"+task.OwnerName+"に見ていただきます") || !strings.Contains(notices[0], "今回だけです") {
		t.Errorf("notice = %v", notices)
	}
	if got := k.prompt(k.now(), first, nil, nil, "", false, ""); !strings.Contains(got, "## 仕組みで直せそうなこと") || !strings.Contains(got, "<仕組みで直せそうなこと>") {
		t.Error("the prompt does not ask for candidates")
	}
	// A night with no candidate tells nothing.
	out = answer(first, "変えていません。")
	k.AddNote(Note{Text: "気づいたことです。"})
	k.Sleep(context.Background(), false)
	if len(notices) != 1 {
		t.Errorf("notices = %v", notices)
	}
}
