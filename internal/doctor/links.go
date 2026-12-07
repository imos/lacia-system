package doctor

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/imos/lacia-system"
	"github.com/imos/lacia-system/internal/mdlink"
	"github.com/imos/lacia-system/internal/task"
)

// links finds where the links of the records point. A link is written
// relative to its file, as Git reads it; the site's addresses (/tasks/...,
// /files/...) that older records hold are followed back to the files the
// pages show (T1475).
type links struct {
	root  string
	tasks map[string]string // task ID -> its directory
}

var taskDirName = regexp.MustCompile(`^([A-Z][0-9]+)(?:-[a-z0-9-]+)?$`)

func newLinks(root string) *links {
	l := &links{root: root, tasks: map[string]string{}}
	for _, pattern := range []string{"areas/*/tasks/*/*", "*/tasks/*/*"} {
		dirs, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		for _, d := range dirs {
			if m := taskDirName.FindStringSubmatch(filepath.Base(d)); m != nil && isDir(d) {
				rel, _ := filepath.Rel(root, d)
				l.tasks[m[1]] = filepath.ToSlash(rel)
			}
		}
	}
	return l
}

// broken tells whether the link dest of the file at from (a repository
// path) points at nothing, and, when one place fits, the link to write
// instead.
func (l *links) broken(from, dest string) (bool, string) {
	if inner, ok := strings.CutPrefix(dest, "<"); ok {
		dest = strings.TrimSuffix(inner, ">")
	}
	u, err := url.Parse(dest)
	if err != nil || u.Host != "" || u.IsAbs() {
		return false, ""
	}
	if name, ok := strings.CutPrefix(u.Path, lacia.DesignRoot); ok {
		return !lacia.DesignDocumentExists(name), ""
	}
	if strings.HasPrefix(dest, "/") {
		target, ok := l.siteTarget(dest)
		return ok && target != "" && !l.found(target), ""
	}
	target, _, ok := mdlink.Resolve(from, dest)
	if !ok || l.found(target) {
		return false, ""
	}
	return true, l.suggest(from, dest)
}

// found is true when the target is there, or is in a files/ directory that
// this copy of the records does not hold: files/ stays out of Git.
func (l *links) found(target string) bool {
	if exists(l.root, target) {
		return true
	}
	if before, _, ok := strings.Cut(target+"/", "/"+task.FilesDir+"/"); ok && strings.Contains(before, "/") {
		return !isDir(filepath.Join(l.root, filepath.FromSlash(before), task.FilesDir))
	}
	return false
}

// siteTarget turns an address of the site into the repository path of the
// file its page shows. ok is false for the pages that show no file, and the
// target is empty when the page does not depend on one; neither is checked.
func (l *links) siteTarget(dest string) (target string, ok bool) {
	p, _, _ := strings.Cut(dest, "#")
	p, _, _ = strings.Cut(p, "?")
	if plain, err := url.PathUnescape(p); err == nil {
		p = plain
	}
	parts := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 4)
	switch parts[0] {
	case "files":
		return strings.TrimPrefix(p, "/files/"), true
	case "self":
		if len(parts) > 2 && parts[1] == "memory" {
			return path.Join("memory", strings.Join(parts[2:], "/")), true
		}
		return "", false
	case "tasks", "routines":
		if len(parts) < 2 || parts[1] == "" {
			return "", false
		}
		dir := l.tasks[parts[1]]
		if parts[0] == "routines" {
			dir = l.routineDir(parts[1])
		}
		if dir == "" {
			return parts[0] + "/" + parts[1], true
		}
		if len(parts) == 4 && parts[2] == "files" {
			return dir + "/" + parts[3], true
		}
		if len(parts) == 4 && parts[2] == task.ArtifactsDir {
			return dir + "/" + task.ArtifactsDir + "/" + parts[3], true
		}
		return dir, true
	}
	return "", false
}

func (l *links) routineDir(id string) string {
	for _, pattern := range []string{"areas/*/routines/" + id, "routines/" + id} {
		if dirs, _ := filepath.Glob(filepath.Join(l.root, filepath.FromSlash(pattern))); len(dirs) > 0 {
			rel, _ := filepath.Rel(l.root, dirs[0])
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

// suggest finds the one file a broken relative link most likely meant:
// the same path counted from the top of the records, or the same path
// inside the task whose ID it names.
func (l *links) suggest(from, dest string) string {
	p, fragment, _ := strings.Cut(dest, "#")
	clean := path.Clean(p)
	for strings.HasPrefix(clean, "../") {
		clean = strings.TrimPrefix(clean, "../")
	}
	var candidates []string
	if clean != "." && clean != ".." && exists(l.root, clean) {
		candidates = append(candidates, clean)
	}
	segments := strings.Split(clean, "/")
	for i, s := range segments {
		if m := taskDirName.FindStringSubmatch(s); m != nil && l.tasks[m[1]] != "" {
			c := path.Join(append([]string{l.tasks[m[1]]}, segments[i+1:]...)...)
			if exists(l.root, c) && (len(candidates) == 0 || candidates[0] != c) {
				candidates = append(candidates, c)
			}
			break
		}
	}
	if len(candidates) != 1 {
		return ""
	}
	rel, err := filepath.Rel(path.Dir(from), candidates[0])
	if err != nil {
		return ""
	}
	if fragment != "" {
		return filepath.ToSlash(rel) + "#" + fragment
	}
	return filepath.ToSlash(rel)
}

// file lists the broken links of one Markdown file, one line each.
func (l *links) file(rel, text string) []string {
	var out []string
	// A draft counts its links from where it is to be placed.
	from := path.Join(mdlink.LinksFrom(rel, text), path.Base(rel))
	fenced := false
	for n, line := range strings.Split(text, "\n") {
		if mdlink.Fence(line) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, link := range mdlink.Find(line) {
			bad, instead := l.broken(from, link.Dest)
			if !bad {
				continue
			}
			entry := fmt.Sprintf("%s:%d %s", rel, n+1, link.Dest)
			if instead != "" {
				entry += "（正しくは " + instead + " かもしれません）"
			}
			out = append(out, entry)
		}
	}
	return out
}

// FileLinks checks the links of a Markdown file just saved at rel, a
// repository path, against the records at root. Saving has already
// succeeded; the lines are advice for the writer.
func FileLinks(root, rel, text string) []string {
	return newLinks(root).file(rel, text)
}

// readText reads a Markdown file for the link check.
func readText(p string) (string, bool) {
	data, err := os.ReadFile(p)
	return string(data), err == nil
}
