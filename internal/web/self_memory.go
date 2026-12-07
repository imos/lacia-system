package web

import (
	"html/template"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The memories she reads only when the task at hand calls for them live
// under memory/: the index, a page for each scene and each person, and a
// book of memories by month. Names are ASCII so that every file system can
// hold them (T1466).
const memoryDir = "memory"

var memoryKinds = []struct{ Dir, Label string }{
	{"scenes", "場面の記憶"},
	{"people", "人の覚え書き"},
	{"memories", "思い出の帳面"},
}

// memoryPage is the path under memory/ that the self pages show.
var memoryPage = regexp.MustCompile(`^(?:index|(?:scenes|people|memories)/[a-z0-9][a-z0-9-]*)\.md$`)

type memoryLink struct{ Path, Title string }

type memoryGroup struct {
	Label string
	Links []memoryLink
}

type memoryShelf struct {
	Index  bool
	Groups []memoryGroup
}

// memoryList finds the index and the pages of each kind, with the title of
// each page from its first heading.
func memoryList(root string) memoryShelf {
	var shelf memoryShelf
	if _, err := os.Stat(filepath.Join(root, memoryDir, "index.md")); err == nil {
		shelf.Index = true
	}
	for _, kind := range memoryKinds {
		names, _ := filepath.Glob(filepath.Join(root, memoryDir, kind.Dir, "*.md"))
		sort.Strings(names)
		if kind.Dir == "memories" {
			sort.Sort(sort.Reverse(sort.StringSlice(names)))
		}
		group := memoryGroup{Label: kind.Label}
		for _, name := range names {
			rel := kind.Dir + "/" + filepath.Base(name)
			if !memoryPage.MatchString(rel) {
				continue
			}
			group.Links = append(group.Links, memoryLink{Path: rel, Title: memoryTitle(name, rel)})
		}
		if len(group.Links) > 0 {
			shelf.Groups = append(shelf.Groups, group)
		}
	}
	return shelf
}

func memoryTitle(file, rel string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return rel
	}
	for _, line := range strings.Split(string(data), "\n") {
		if title, ok := strings.CutPrefix(line, "# "); ok {
			if title = strings.TrimSpace(title); title != "" {
				return title
			}
		}
	}
	return rel
}

type selfMemoryData struct {
	Path string
	Body template.HTML
}

// selfMemory shows one page under memory/, with links to the other pages,
// the tasks and the notes it names.
func (s *Server) selfMemory(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if !memoryPage.MatchString(rel) {
		s.fail(w, http.StatusNotFound, "その記憶は表示できません。")
		return
	}
	data, err := os.ReadFile(filepath.Join(s.Store.Root(), memoryDir, filepath.FromSlash(rel)))
	if err != nil {
		s.fail(w, http.StatusNotFound, "memory/"+rel+" は見つかりませんでした。")
		return
	}
	body := renderMarkdown(memorySources(string(data)), path.Join(memoryDir, path.Dir(rel)))
	s.render(w, http.StatusOK, "self-memory", "レイシアの記憶", selfMemoryData{Path: "memory/" + rel, Body: body})
}

// memorySource finds the notes a memory names as its source. Task IDs
// become links on every page, in renderMarkdown.
var memorySource = regexp.MustCompile("`[^`]*`|\\[[^\\]]*\\]\\([^)]*\\)|notice:([0-9]+)")

// memorySources turns the notes named in the text into links, leaving code
// and links already written as they are.
func memorySources(text string) string {
	return memorySource.ReplaceAllStringFunc(text, func(m string) string {
		if sub := memorySource.FindStringSubmatch(m); sub[1] != "" {
			return "[notice:" + sub[1] + "](/self/notices/" + sub[1] + ")"
		}
		return m
	})
}

// selfNotice opens the day of the notes log that holds the note.
func (s *Server) selfNotice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.NoticeLog == "" || !regexp.MustCompile(`^[0-9]+$`).MatchString(id) {
		s.fail(w, http.StatusNotFound, "その書き留めは見つかりませんでした。")
		return
	}
	root := s.Store.Root()
	names, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(s.NoticeLog), "*", "*.md"))
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	mark := "<!-- notice:" + id + " -->"
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil || !strings.Contains(string(data), mark) {
			continue
		}
		if rel, err := filepath.Rel(root, name); err == nil {
			http.Redirect(w, r, "/files/"+escapePath(filepath.ToSlash(rel)), http.StatusFound)
			return
		}
	}
	s.fail(w, http.StatusNotFound, "その書き留めは見つかりませんでした。")
}
