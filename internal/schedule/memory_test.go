package schedule

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemory(t *testing.T) {
	root := t.TempDir()
	if got := Memory(root); got != "" {
		t.Fatalf("Memory without files = %q, want empty", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("memory/self.md", "# わたしのこと\n\n見方\n")
	write("memory/index.md", "# 記憶の目次\n")
	got := Memory(root)
	if !strings.Contains(got, "## `memory/self.md`\n\n# わたしのこと\n\n見方\n") || !strings.Contains(got, "## `memory/index.md`") {
		t.Fatalf("Memory = %q", got)
	}
	if strings.Contains(got, "memory/profile.md") {
		t.Fatalf("Memory names a missing file: %q", got)
	}
	if strings.Index(got, "memory/self.md") > strings.Index(got, "memory/index.md") {
		t.Fatalf("Memory is out of order: %q", got)
	}

	write("memory/profile.md", strings.Repeat("あ", memoryFileLimit+10))
	got = Memory(root)
	if !strings.Contains(got, "続きは `memory/profile.md` にあります") {
		t.Fatalf("a long file is not cut: %q", got[:200])
	}
	if n := strings.Count(got[:strings.Index(got, "（長いので")], "あ"); n != memoryFileLimit {
		t.Fatalf("kept %d runes of the long file, want %d", n, memoryFileLimit)
	}
}
