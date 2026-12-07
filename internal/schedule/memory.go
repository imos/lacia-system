package schedule

import (
	"os"
	"path/filepath"
	"strings"
)

// MemoryFiles are the records a conversation the owner talks with is given
// when it starts: what the owner told about themselves and the family, what
// the assistant has come to think of itself, and the index that leads to
// the memories read only when the task at hand calls for them. Before these
// were handed over, the rules only asked the conversation to read them, and
// conversations started from a terminal mostly did not (T1466).
var MemoryFiles = []string{"memory/profile.md", "memory/self.md", "memory/index.md"}

// memoryFileLimit and memoryLimit keep a file that grew too long from
// crowding out the rules and the request. The index and the rewrite at night
// keep the files far below these.
const (
	memoryFileLimit = 8000
	memoryLimit     = 16000
)

// Memory is the block of the records in MemoryFiles that exist under root,
// to be added after the rules. It is empty when none of them exists.
func Memory(root string) string {
	var b strings.Builder
	left := memoryLimit
	for _, rel := range MemoryFiles {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(data))
		if text == "" {
			continue
		}
		limit := min(memoryFileLimit, left)
		if limit <= 0 {
			break
		}
		if r := []rune(text); len(r) > limit {
			text = string(r[:limit]) + "\n\n（長いので、ここで切りました。続きは `" + rel + "` にあります。）"
			limit = 0
		}
		left -= len([]rune(text))
		if b.Len() == 0 {
			b.WriteString("\n\n---\n\nここからは、いつも読む記憶です。会話を始めたときの内容なので、途中で書き直されたと知らされたら、そのファイルを読み直してください。\n")
		}
		b.WriteString("\n## `" + rel + "`\n\n" + text + "\n")
	}
	return b.String()
}
