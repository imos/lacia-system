package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/request"
	"github.com/imos/lacia-system/internal/self"
	"github.com/imos/lacia-system/internal/task"
	"github.com/imos/lacia-system/internal/testrecords"
)

// TestRelativeLinksOpenOnEveryPage writes links the way the records are
// written in Git, relative to the file they are in, and opens every link and
// image each page makes of them (T1475).
func TestRelativeLinksOpenOnEveryPage(t *testing.T) {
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
	write("AGENTS.md", "# 規則\n")
	store, err := task.Open(testrecords.Init(t, root))
	if err != nil {
		t.Fatal(err)
	}
	testrecords.CloseLater(t, store)
	other, _ := store.Create(task.NewTask{Area: "work", Title: "前のタスク", Status: task.Done})
	tk, _ := store.Create(task.NewTask{Area: "work", Title: "リンクのタスク", Status: task.Doing})
	dir := filepath.ToSlash(tk.Dir)
	write(dir+"/task.md", "---\nid: "+tk.ID+"\ntitle: リンクのタスク\nstatus: doing\ncreated: "+tk.Created+"\n---\n\n## いまの資料\n\n"+
		"[資料](artifacts/plan.md)、![図](artifacts/figure.svg)、[補足](notes.md)、[前のタスク](../"+filepath.Base(other.Dir)+"/task.md)、"+
		"[記憶の目次](../../../../../memory/index.md)、[知識](../../../knowledge/a.md#手順)、"+other.ID+"を見ました。\n")
	write(dir+"/notes.md", "# 補足\n\n[資料](artifacts/plan.md)\n")
	write(dir+"/artifacts/plan.md", "# 資料\n\n![図](figure.svg)と[本文](../task.md)と[わたしのこと](../../../../../../memory/self.md)\n")
	write(dir+"/artifacts/memory-draft.md", "<!-- lacia:links-from memory/ -->\n# 下書き\n\n[オーナーさん](people/owner.md)\n")
	write(dir+"/artifacts/figure.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	write("areas/work/knowledge/a.md", "# 知識\n\n## 手順\n\n[タスク](../tasks/"+strings.TrimPrefix(dir, "areas/work/tasks/")+"/task.md)と[規則](../../../AGENTS.md)\n")
	write("memory/self.md", "# わたしのこと\n\n- [2026-12-07] [記憶の目次](index.md)と[オーナーさん](people/owner.md)を読みます。（"+tk.ID+"）\n")
	write("memory/index.md", "# 記憶の目次\n\n- [オーナーさん](people/owner.md)\n- [わたしのこと](self.md)\n")
	write("memory/people/owner.md", "# オーナーさん\n\n[目次](../index.md)と[知識](../../areas/work/knowledge/a.md)\n")
	if err := store.Reload(); err != nil {
		t.Fatal(err)
	}
	q, err := request.Open(testDir(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	q.Add(request.Request{ID: "ask-links", Source: "Web", TaskID: tk.ID, ReplyTo: request.Chat, Text: "まとめてください。"})
	q.Resolve("ask-links", request.Done, "[資料](artifacts/plan.md)にまとめました。", "", false)
	keeper := &self.Keeper{Records: store.Records(), Name: "memory/self.md", State: testDir(t, t.TempDir())}
	h, err := (&Server{Store: store, Self: keeper, Requests: q}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	open := func(target string) (int, string) {
		t.Helper()
		for range 3 {
			req := httptest.NewRequest("GET", target, nil)
			req.RemoteAddr, req.Host = "127.0.0.1:40000", "127.0.0.1:8080"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusFound {
				return rec.Code, rec.Body.String()
			}
			target = rec.Header().Get("Location")
		}
		return http.StatusFound, ""
	}

	// Each page, and the links its Markdown must make.
	pages := map[string][]string{
		"/self":                        {`href="/self/memory/index.md"`, `href="/self/memory/people/owner.md"`, `href="/tasks/` + tk.ID + `"`},
		"/self/memory/index.md":        {`href="/self/memory/people/owner.md"`, `href="/self"`},
		"/self/memory/people/owner.md": {`href="/self/memory/index.md"`, `href="/files/areas/work/knowledge/a.md"`},
		"/tasks/" + tk.ID:              {`href="/tasks/` + tk.ID + `/files/artifacts/plan.md"`, `src="/tasks/` + tk.ID + `/files/artifacts/figure.svg"`, `href="/tasks/` + other.ID + `"`, `href="/self/memory/index.md"`, `href="/files/areas/work/knowledge/a.md#%E6%89%8B%E9%A0%86"`},
		"/tasks/" + tk.ID + "/files/artifacts/plan.md":         {`src="/tasks/` + tk.ID + `/files/artifacts/figure.svg"`, `href="/tasks/` + tk.ID + `"`, `href="/self"`},
		"/tasks/" + tk.ID + "/files/artifacts/memory-draft.md": {`href="/self/memory/people/owner.md"`},
		"/files/areas/work/knowledge/a.md":                     {`href="/tasks/` + tk.ID + `"`, `href="/files/AGENTS.md"`},
	}
	local := regexp.MustCompile(`(?:href|src)="(/(?:files|tasks|self|routines)[^"]*)"`)
	for page, wants := range pages {
		code, body := open(page)
		if code != http.StatusOK {
			t.Errorf("%s = %d", page, code)
			continue
		}
		content := body
		if i := strings.Index(body, "<main>"); i >= 0 {
			content = body[i:]
		}
		for _, want := range wants {
			if !strings.Contains(content, want) {
				t.Errorf("%s lacks %s", page, want)
			}
		}
		for _, m := range local.FindAllStringSubmatch(content, -1) {
			target, _, _ := strings.Cut(strings.ReplaceAll(m[1], "&amp;", "&"), "#")
			if strings.Contains(target, "?") || strings.HasSuffix(target, "/log") {
				continue
			}
			if code, _ := open(target); code != http.StatusOK {
				t.Errorf("%s links to %s, which answers %d", page, m[1], code)
			}
		}
	}

	// A reply on the task page counts from the task's directory.
	if _, body := open("/tasks/" + tk.ID); !strings.Contains(body, `<a href="/tasks/`+tk.ID+`/files/artifacts/plan.md">資料</a>にまとめました。`) {
		t.Errorf("the reply's link does not count from the task")
	}

	// Links written before the pages changed still open.
	for old, want := range map[string]string{
		"/requests/ask-links":                    "/tasks/" + tk.ID,
		"/tasks/" + tk.ID + "/artifacts/plan.md": "/tasks/" + tk.ID + "/files/artifacts/plan.md",
	} {
		req := httptest.NewRequest("GET", old, nil)
		req.RemoteAddr, req.Host = "127.0.0.1:40000", "127.0.0.1:8080"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
			t.Errorf("%s = %d %q, want %s", old, rec.Code, rec.Header().Get("Location"), want)
		}
	}
	if code, _ := open("/requests/ask-missing"); code != http.StatusNotFound {
		t.Errorf("a missing request = %d", code)
	}
}

func TestTaskIDsBecomeLinks(t *testing.T) {
	got := string(renderMarkdown("T1475とX102を見ます。\n[T1474の図](../T1474/task.md)と`T1473`と<https://example.com/T1472>。\n\n```\nT1471\n```\n\n## T1470の見出し\n", "areas/work/tasks/2026-12/T1475"))
	for _, want := range []string{
		`<a href="/tasks/T1475">T1475</a>と<a href="/tasks/X102">X102</a>を見ます。` + "\n",
		`<a href="/tasks/T1474">T1474の図</a>`,
		`<code>T1473</code>`,
		`<a href="https://example.com/T1472">https://example.com/T1472</a>`,
		"<pre><code>T1471\n</code></pre>",
		`<a href="/tasks/T1470">T1470</a>の見出し`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "<a ") != 5 {
		t.Errorf("links = %d:\n%s", strings.Count(got, "<a "), got)
	}
	for _, plain := range []string{"T12", "AT1475", "T1475a", "T123456"} {
		if got := string(renderMarkdown(plain, "")); strings.Contains(got, "<a ") {
			t.Errorf("%s became a link: %s", plain, got)
		}
	}
}
