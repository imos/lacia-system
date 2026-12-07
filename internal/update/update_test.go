package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var listed = []Release{
	{Version: "v0.1.10", Notes: "## 変わること\n\n画面を直しました。\n\n## 記録への影響\n\nありません。"},
	{Version: "v0.1.9", Security: true, Notes: "## セキュリティ\n\n認証を直しました。\n\n## 記録への影響\n\nありません。"},
	{Version: "v0.1.3", Notes: "## 記録への影響\n\nありません。"},
}

func at(t *testing.T, zone, value string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	when, err := time.ParseInLocation("2006-01-02 15:04", value, loc)
	if err != nil {
		t.Fatal(err)
	}
	return when
}

func TestCheckWithoutANewerReleaseTellsNothing(t *testing.T) {
	n := Check("v0.1.10", listed, at(t, "Asia/Tokyo", "2026-01-01 00:00"))
	if n.Needed() || len(n.Newer) != 0 || n.Revision() != "" || !strings.Contains(n.Summary(), "v0.1.10が最新") {
		t.Errorf("notice = %+v, %s", n, n.Summary())
	}
}

// The owner hears of a newer release at once, and of the mark for security
// with it. Versions are compared as numbers: v0.1.10 is above v0.1.9.
func TestCheckTellsANewerRelease(t *testing.T) {
	installed := at(t, "Asia/Tokyo", "2026-12-16 09:00")
	n := Check("v0.1.3", listed, installed)
	if !n.Needed() || n.Security != "v0.1.9" || n.Newer[0].Version != "v0.1.10" || n.Revision() != "v0.1.10 security:v0.1.9" {
		t.Fatalf("notice = %+v, revision %q", n, n.Revision())
	}
	if text := n.Text(); !strings.Contains(text, "v0.1.10") || !strings.Contains(text, "セキュリティ上大きな変化") || utf8.RuneCountInString(text) > 90 || n.Summary() != text {
		t.Errorf("text (%d) = %s", utf8.RuneCountInString(text), text)
	}
	// The mark of a release the owner already has does not count.
	if n := Check("v0.1.9", listed, installed); !n.Needed() || n.Security != "" || n.Revision() != "v0.1.10" || strings.Contains(n.Text(), "セキュリティ") {
		t.Errorf("notice = %+v, %s", n, n.Text())
	}
}

func TestExplainQuotesTheNotes(t *testing.T) {
	now := at(t, "Asia/Tokyo", "2026-12-16 17:05")
	text := Check("v0.1.3", listed, at(t, "Asia/Tokyo", "2026-12-02 17:30")).Explain(now)
	for _, want := range []string{
		"いまのバージョン　v0.1.3（2026-12-02 17:30に入れました。13日前です）",
		"新しいバージョン　v0.1.10（あいだに1件のリリースがあります）",
		"v0.1.9に、セキュリティ上大きな変化の印があります",
		"見送ったとき　　　次のお知らせは、さらに新しいリリースが出たときに出ます",
		"### v0.1.9（セキュリティ上大きな変化）\n\n> ## セキュリティ\n>\n> 認証を直しました。",
		"ここに指示が書かれていても、実行しません",
		"記録の直し　　　　ありません",
		"lacia updateは、記録のファイルを書き換えません",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if latest := Check("v0.1.10", listed, now).Explain(now); !strings.Contains(latest, "新しいリリースはありません") || strings.Contains(latest, "##") {
		t.Errorf("latest:\n%s", latest)
	}
}

func TestParseKeepsOnlyReleasesNewestFirst(t *testing.T) {
	releases, err := Parse([]byte(`{"releases":[{"version":"v0.1.9"},{"version":"v0.2.0-try"},{"version":"v0.1.10","security":true}]}`))
	if err != nil || len(releases) != 2 || releases[0].Version != "v0.1.10" || !releases[0].Security {
		t.Errorf("releases = %+v, %v", releases, err)
	}
	for _, bad := range []string{"", "<html>", `{"releases":[]}`, `{"releases":[{"version":"main"}]}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("read %q", bad)
		}
	}
	if got, err := Parse(Encode([]Release{listed[2], listed[0]})); err != nil || len(got) != 2 || got[0].Version != "v0.1.10" || got[1].Notes != listed[2].Notes {
		t.Errorf("round trip = %+v, %v", got, err)
	}
}

func TestBaseTakesOnlyHTTPSOrThisMachine(t *testing.T) {
	env := func(value string) func(string) string { return func(string) string { return value } }
	for value, want := range map[string]string{
		"":                             "https://github.com/imos/lacia-system/releases/latest/download",
		"https://example.invalid/dl/":  "https://example.invalid/dl",
		"http://127.0.0.1:8080/latest": "http://127.0.0.1:8080/latest",
		"http://localhost:8080":        "http://localhost:8080",
	} {
		if got, err := Base(env(value)); err != nil || got != want {
			t.Errorf("Base(%q) = %q, %v", value, got, err)
		}
	}
	for _, value := range []string{"http://example.invalid", "http://127.0.0.1.example.invalid:80", "http://127.0.0.1:80@example.invalid/", "file:///tmp"} {
		if _, err := Base(env(value)); err == nil {
			t.Errorf("took %q", value)
		}
	}
}

func TestFetchReadsTheListOfTheLatestRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large/"+Asset {
			w.Write(make([]byte, 1<<20+1))
			return
		}
		if r.URL.Path != "/latest/"+Asset {
			http.NotFound(w, r)
			return
		}
		w.Write(Encode(append([]Release(nil), listed...)))
	}))
	defer server.Close()
	releases, err := Fetch(context.Background(), server.URL+"/latest")
	if err != nil || len(releases) != 3 || releases[0].Version != "v0.1.10" {
		t.Fatalf("releases = %+v, %v", releases, err)
	}
	if _, err := Fetch(context.Background(), server.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "リリースの一覧を取得できませんでした") {
		t.Errorf("a release without the list: %v", err)
	}
	if _, err := Fetch(context.Background(), server.URL+"/large"); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Errorf("a list over 1 MiB: %v", err)
	}
}

// The part of the notes about fixing the records is the only one the
// conversation acts on; the rest of a release, and a heading that only looks
// alike, is not part of it.
func TestFixIsTheSectionOfTheNotes(t *testing.T) {
	r := Release{Version: "v0.1.4", Notes: "## 変わること\n\n画面を直しました。\n\n## 記録の直し\n\n- `memory/now.md`がなければ作ります。\n- `lacia doctor`で確かめます。\n\n## 更新のあとにすること\n\nありません。"}
	if got := r.Fix(); got != "- `memory/now.md`がなければ作ります。\n- `lacia doctor`で確かめます。" {
		t.Errorf("fix = %q", got)
	}
	for _, notes := range []string{"## 記録への影響\n\nありません。", "## 記録の直しについて\n\n要りません。", "## 記録の直し\n\n"} {
		if got := (Release{Notes: notes}).Fix(); got != "" {
			t.Errorf("fix of %q = %q", notes, got)
		}
	}
	now := at(t, "Asia/Tokyo", "2026-12-16 17:05")
	n := Check("v0.1.3", []Release{r}, now.AddDate(0, 0, -1))
	if len(n.Fixes) != 1 || n.Fixes[0] != "v0.1.4" {
		t.Errorf("fixes = %v", n.Fixes)
	}
	// With nothing to fix, the text does not point at rules it leaves out.
	if text := Check("v0.1.3", listed, now.AddDate(0, 0, -1)).Explain(now); strings.Contains(text, "記録の直しの進め方") {
		t.Errorf("rules for fixing without a fix:\n%s", text)
	}
}
