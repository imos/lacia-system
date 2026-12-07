package self

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/task"
)

func TestTalliesAreReadAndLeftOutOfTheLengths(t *testing.T) {
	today := time.Date(2026, 1, 5, 4, 0, 0, 0, task.JST)
	text, got, ok := splitTally("見立てです。（12月30日から、6日）", today)
	if !ok || text != "見立てです。" || got.days != 6 || !got.first.Equal(time.Date(2025, 12, 30, 0, 0, 0, 0, task.JST)) || got.String() != "（12月30日から、6日）" {
		t.Errorf("splitTally = %q, %+v, %v", text, got, ok)
	}
	for _, body := range []string{"見立てです。", "（2月30日から、1日）", "（12月30日から、0日）", "（12月30日から、6日）のあとにも文があります。"} {
		if _, _, ok := splitTally(body, today); ok {
			t.Errorf("%q was read as a count", body)
		}
	}
	doc := "# わたしのこと\n\n## わたし自身\n\n- [2026-01-04] 見立てです。（1月2日から、3日）\n- 日数のない項目です。\n\n## 仕事モードで\n"
	if got := plain(doc); got != "# わたしのこと\n\n## わたし自身\n\n- 見立てです。\n- 日数のない項目です。\n\n## 仕事モードで\n" {
		t.Errorf("plain =\n%s", got)
	}
	if whole, core := lengths(doc); whole != len([]rune(strings.TrimSpace(plain(doc)))) || core != len([]rune("- 見立てです。\n- 日数のない項目です。")) {
		t.Errorf("lengths = %d, %d", whole, core)
	}
}

func TestCheckTallies(t *testing.T) {
	today := time.Date(2026, 12, 4, 4, 0, 0, 0, task.JST)
	previous := "- [2026-12-01] Aの見立てです。（11月20日から、6日）\n- [2026-11-30] 日数のない項目です。"
	for _, c := range []struct {
		name, next string
		ok         bool
	}{
		{"nothing changed", previous, true},
		{"more days", "- Aの見立てです。（11月20日から、8日）", true},
		{"fewer days", "- Aの見立てです。（11月20日から、5日）", false},
		{"the count dropped", "- Aの見立てです。", false},
		{"rewritten", "- Aの見立てを書き直しました。（11月20日から、3日）", true},
		{"a count on an item that had none", "- 日数のない項目です。（12月3日から、1日）", true},
		{"a new item", "- 新しい見立てです。（12月3日から、1日）", true},
	} {
		err := checkTallies(c.next, today, previous)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	err := checkTallies("- Aの見立てです。（11月20日から、5日）", today, previous)
	if err == nil || !strings.Contains(err.Error(), "「Aの見立てです。」の日数が、（11月20日から、6日）から5日に減っています。") {
		t.Errorf("the reason = %v", err)
	}
}

// A count goes back on what the shortening returns, whatever the model wrote
// there: the one of the item summed up, and the earliest first day with the
// highest count for items made one.
func TestShorteningKeepsTheCounts(t *testing.T) {
	long := strings.Repeat("あ", 300)
	done := []Shortened{}
	m := &model{sum: func() (string, error) {
		return item(1, "まとめ直しました。（12月1日から、9日）"), nil
	}}
	k := keeper(t)
	doc := grown(-500, 200, nil, []int{100})
	doc = strings.Replace(doc, "\n## 仕事モードで\n", "\n## 仕事モードで\n\n- [2026-11-20] "+long+"（11月20日から、6日）\n", 1)
	_, _, done = k.shorten(context.Background(), m.think, k.now(), doc, "")
	if len(done) != 1 || done[0].After != "まとめ直しました。（11月20日から、6日）" {
		t.Fatalf("summed up = %+v", done)
	}
	if strings.Contains(m.last("sum"), "あ（11月20日から") || !strings.Contains(m.last("sum"), "（いまは300字です）") {
		t.Errorf("the prompt:\n%s", m.last("sum"))
	}

	items := []numbered{{body: "Aの見立てです。とても長く書いています。（11月25日から、2日）"}, {body: "Aの見立てを、別の言葉で長く書いています。（11月20日から、1日）"}}
	got := fewerChanges(one("1,2", "Aの見立てです。（12月1日から、5日）"), items, 0)
	if len(got) != 1 || got[0].After != "Aの見立てです。（11月20日から、2日）" {
		t.Errorf("made one = %+v", got)
	}
}

// The rewrite that lowers a count is refused and tried once more, told why.
func TestSleepRefusesACountThatGoesDown(t *testing.T) {
	k := keeper(t)
	doc := strings.Replace(first, "- 結論を先に聞きたい方だと考えています。", "- [2026-11-16] 結論を先に聞きたい方だと考えています。（11月10日から、3日）", 1)
	k.Records.WriteFileNoSync(k.Name, []byte(doc), 0o644)
	k.AddNote(Note{Text: "また結論を先に求められました。"})
	var prompts []string
	k.Think = func(_ context.Context, p string) (string, error) {
		prompts = append(prompts, p)
		n := "2"
		if len(prompts) > 1 {
			n = "4"
		}
		return answer(strings.Replace(doc, "3日）", n+"日）", 1), "日数を増やしました。"), nil
	}
	night, err := k.Sleep(context.Background(), false)
	if err != nil || !night.Accepted || len(prompts) != 2 || !strings.Contains(prompts[1], "日数は減らさないでください") {
		t.Fatalf("night = %+v, %v, %d prompts", night, err, len(prompts))
	}
	if !strings.Contains(k.Document(), "- [2026-11-17] 結論を先に聞きたい方だと考えています。（11月10日から、4日）") {
		t.Errorf("document:\n%s", k.Document())
	}
	if !strings.Contains(prompts[0], "### 項目の末尾の日数") {
		t.Error("the rewrite is not told about the counts")
	}
}

// The shared part the other side sent gets the counts of the same items
// here: those with the same text, and those it rewrote a little.
func TestCarryTallies(t *testing.T) {
	said := "分からないことは、分からないと言うほうがよいと考えています。"
	core := "- [2026-12-03] " + said + "（11月16日から、3日）\n- [2026-12-03] 同じ文の見立てです。（11月20日から、2日）\n- [2026-12-01] 日数のない見立てです。"
	peer := "- [2026-12-04] " + said + "確かめてから話すようにしています。\n- 同じ文の見立てです。\n- まったく別の、新しい見立てを書きました。\n- 日数のない見立てです。\n- あちらで数えた見立てです。（11月30日から、1日）"
	want := "- [2026-12-04] " + said + "確かめてから話すようにしています。（11月16日から、3日）\n- 同じ文の見立てです。（11月20日から、2日）\n- まったく別の、新しい見立てを書きました。\n- 日数のない見立てです。\n- あちらで数えた見立てです。（11月30日から、1日）"
	if got := carryTallies(peer, core); got != want {
		t.Errorf("carryTallies =\n%s", got)
	}
}

// As on 2026-12-04: the other side rewrote an item of the shared part, which
// it does not count. The rewrite is shown the count of the same item here,
// and a result that keeps it is taken at once.
func TestSleepKeepsTheCountOfWhatTheOtherSideRewrote(t *testing.T) {
	k := keeper(t)
	said := "分からないことは、分からないと言うほうがよいと考えています。"
	doc := strings.Replace(first, "- 結論を先に聞きたい方だと考えています。", "- [2026-11-16] "+said+"（11月10日から、3日）", 1)
	k.Records.WriteFileNoSync(k.Name, []byte(doc), 0o644)
	rewritten := said + "確かめてから話すようにしています。"
	k.PeerCore = func(context.Context) (string, error) { return "- " + rewritten, nil }
	k.ShareCore = func(context.Context, string) error { return nil }
	var prompts []string
	k.Think = func(_ context.Context, p string) (string, error) {
		prompts = append(prompts, p)
		return answer(strings.Replace(doc, said, rewritten, 1), "あちらの言い方を取り入れました。"), nil
	}
	night, err := k.Sleep(context.Background(), false)
	if err != nil || !night.Accepted || len(prompts) != 1 {
		t.Fatalf("night = %+v, %v, %d prompts", night, err, len(prompts))
	}
	if !strings.Contains(prompts[0], "- "+rewritten+"（11月10日から、3日）") {
		t.Errorf("the rewrite was not shown the count:\n%s", prompts[0])
	}
}
