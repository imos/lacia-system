package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/self"
	"github.com/imos/lacia-system/internal/task"
	"github.com/imos/lacia-system/internal/testrecords"
)

func TestSelfMemory(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(task.ConfigFile, `{"areas":["work"]}`)
	write("memory/index.md", "# 記憶の目次\n\n- [旅行](scenes/life-travel.md)\n")
	write("memory/scenes/life-travel.md", "# 場面：旅行\n\n- 旅先では雨具を入れました。（X105）\n- うれしかったです。（notice:123 T1027）\n- [暮らし](life.md)と[知識](../../areas/personal/knowledge/a.md)\n- `notice:9`はそのままです。\n")
	write("memory/people/owner.md", "# オーナーさん\n")
	write("memory/memories/2026-11.md", "# 2026年11月の思い出\n")
	write("memory/memories/2026-12.md", "# 2026年12月の思い出\n")
	write("memory/people/全角.md", "# 出さない\n")
	write("log/notices/2026-11/2026-11-20.md", "## 10:45 書き留め <!-- notice:123 -->\n\n> うれしかったです。\n")
	store, err := task.Open(testrecords.Init(t, root))
	if err != nil {
		t.Fatal(err)
	}
	testrecords.CloseLater(t, store)
	keeper := &self.Keeper{Records: store.Records(), Name: "memory/self.md", State: testDir(t, t.TempDir())}
	h, err := (&Server{Store: store, Self: keeper, NoticeLog: "log/notices"}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.RemoteAddr, req.Host = "127.0.0.1:40000", "127.0.0.1:8080"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	page := get("/self")
	if page.Code != http.StatusOK {
		t.Fatalf("/self = %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{"整理した記憶", `href="/self/memory/index.md"`, `href="/self/memory/scenes/life-travel.md">場面：旅行</a>`, "人の覚え書き", "思い出の帳面"} {
		if !strings.Contains(body, want) {
			t.Errorf("/self lacks %q", want)
		}
	}
	if strings.Index(body, "2026年12月の思い出") > strings.Index(body, "2026年11月の思い出") {
		t.Errorf("the newest month is not first")
	}
	if strings.Contains(body, "出さない") {
		t.Errorf("/self lists a file whose name is not ASCII")
	}

	scene := get("/self/memory/scenes/life-travel.md")
	if scene.Code != http.StatusOK {
		t.Fatalf("scene = %d", scene.Code)
	}
	body = scene.Body.String()
	for _, want := range []string{`href="/tasks/X105"`, `href="/tasks/T1027"`, `href="/self/notices/123"`, `href="/self/memory/scenes/life.md"`, `href="/files/areas/personal/knowledge/a.md"`, "<code>notice:9</code>"} {
		if !strings.Contains(body, want) {
			t.Errorf("scene lacks %q:\n%s", want, body)
		}
	}

	for _, bad := range []string{"/self/memory/../self.md", "/self/memory/self.md", "/self/memory/people/%E5%85%A8%E8%A7%92.md", "/self/memory/scenes/missing.md"} {
		if rec := get(bad); rec.Code == http.StatusOK {
			t.Errorf("%s = %d, want an error", bad, rec.Code)
		}
	}

	if rec := get("/self/notices/123"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/files/log/notices/2026-11/2026-11-20.md" {
		t.Errorf("notice = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get("/self/notices/999"); rec.Code != http.StatusNotFound {
		t.Errorf("missing notice = %d", rec.Code)
	}
}
