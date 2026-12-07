package task

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavingClosesSpacing(t *testing.T) {
	s := newLayoutStore(t)
	got, _ := s.Create(NewTask{Area: "work", Title: "空白を詰める", Status: Doing})
	body := "## ひとことで\n\nCodex を使います。\n\n> 引用は Git を残します。\n\n参照先は https://example.com です。\n\n## 次にすること\n\nWeb で `lacia task show` を使います。\n"
	if _, err := s.WriteDoc(got.ID, TaskFile, body, "local-claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutFile(got.ID, ArtifactsDir, "report.md", strings.NewReader(body), "local-claude"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{TaskFile, filepath.Join(ArtifactsDir, "report.md")} {
		data, err := os.ReadFile(filepath.Join(s.Root(), got.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Codexを使います。", "> 引用は Git を残します。", "https://example.com です。", "Webで`lacia task show`を使います。"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s lacks %q:\n%s", name, want, data)
			}
		}
	}
}
