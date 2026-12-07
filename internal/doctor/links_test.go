package doctor

import (
	"strings"
	"testing"
)

func TestLinksOfTheSiteAndSuggestions(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".lacia/config.json", `{"format": 2, "areas": ["work"]}`)
	write(t, root, "areas/work/tasks/2026-11/T1001/task.md", taskMD)
	write(t, root, "areas/work/tasks/2026-11/T1001/artifacts/plan.md", "# 資料\n")
	write(t, root, "areas/work/tasks/2026-11/T1002-held/files/big.html", "<p>大きな資料</p>")
	write(t, root, "areas/work/routines/S1004/routine.md", "---\nid: S1004\n---\n")
	write(t, root, "memory/index.md", "# 記憶の目次\n")
	write(t, root, "areas/work/knowledge/a.md", "# 知識\n")
	text := strings.Join([]string{
		"[あり](/tasks/T1001) [あり](/tasks/T1001/files/artifacts/plan.md#上) [あり](/tasks/T1001/artifacts/plan.md) [あり](</routines/S1004?month=2026-12#run-1>)",
		"[あり](/files/areas/work/knowledge/a.md) [あり](/self/memory/index.md) [見ない](/requests/ask-1) [見ない](/chat) [あり](/self)",
		"[ない](/tasks/T9999) [ない](/tasks/T1001/files/artifacts/gone.md) [ない](/files/areas/work/knowledge/b.md) [ない](/self/memory/people/x.md)",
		"[このコピーにない](/tasks/T1001/files/files/big.html) [ある](/tasks/T1002/files/files/big.html) [ない](/tasks/T1002/files/files/small.html)",
		"[数え違い](../../knowledge/a.md) [上から](memory/index.md#目次) [IDから](../../T1001/artifacts/plan.md) [どこにもない](nothing.md)",
	}, "\n")
	got := FileLinks(root, "areas/work/knowledge/c.md", text)
	want := []string{
		"areas/work/knowledge/c.md:3 /tasks/T9999",
		"areas/work/knowledge/c.md:3 /tasks/T1001/files/artifacts/gone.md",
		"areas/work/knowledge/c.md:3 /files/areas/work/knowledge/b.md",
		"areas/work/knowledge/c.md:3 /self/memory/people/x.md",
		"areas/work/knowledge/c.md:4 /tasks/T1002/files/files/small.html",
		"areas/work/knowledge/c.md:5 ../../knowledge/a.md",
		"areas/work/knowledge/c.md:5 memory/index.md#目次（正しくは ../../../memory/index.md#目次 かもしれません）",
		"areas/work/knowledge/c.md:5 ../../T1001/artifacts/plan.md（正しくは ../tasks/2026-11/T1001/artifacts/plan.md かもしれません）",
		"areas/work/knowledge/c.md:5 nothing.md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDraftCountsFromWhereItIsPlaced(t *testing.T) {
	root := t.TempDir()
	write(t, root, "memory/index.md", "# 記憶の目次\n")
	draft := "<!-- lacia:links-from memory/ -->\n[目次](index.md) [ない](people/x.md)\n"
	if got := strings.Join(FileLinks(root, "areas/work/tasks/2026-12/T1001/artifacts/draft.md", draft), "\n"); got != "areas/work/tasks/2026-12/T1001/artifacts/draft.md:2 people/x.md" {
		t.Errorf("got %q", got)
	}
}
