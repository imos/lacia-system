// Package mdlink finds the relative links of Markdown files and works out
// where they point inside a repository. The checks of a record repository
// (lacia doctor) use it.
package mdlink

import (
	"path"
	"regexp"
	"strings"
)

// link matches [text](dest) and ![alt](dest), with an optional title. The
// destination is the first group.
var link = regexp.MustCompile(`!?\[[^\]\n]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

// scheme is the start of an absolute address, such as https: or mailto:.
var scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// Link is the destination of one link in a line, with its byte offsets.
type Link struct {
	Start, End int
	Dest       string
}

func Find(line string) []Link {
	var out []Link
	for _, m := range link.FindAllStringSubmatchIndex(line, -1) {
		out = append(out, Link{Start: m[2], End: m[3], Dest: line[m[2]:m[3]]})
	}
	return out
}

// Fence reports whether a line opens or closes a fenced block of code,
// inside which nothing is a link.
func Fence(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "```")
}

// Resolve works out the repository path a link of the file at from (a
// repository path) points at, and the "#..." part after it. It returns
// false for what is not a relative link inside the repository: an address
// with a scheme, a link that starts with #, / or ~, and one that leaves the
// repository.
func Resolve(from, dest string) (target, fragment string, ok bool) {
	if dest == "" || scheme.MatchString(dest) || strings.ContainsAny(dest[:1], "#/~") {
		return "", "", false
	}
	p, frag, found := strings.Cut(dest, "#")
	if found {
		fragment = "#" + frag
	}
	target = path.Join(path.Dir(from), p)
	if target == ".." || strings.HasPrefix(target, "../") {
		return "", "", false
	}
	return target, fragment, true
}

// placedAt is the mark at the head of a draft that is to be placed
// elsewhere, such as a page for memory/ kept in a task's artifacts/:
// <!-- lacia:links-from memory/ -->. Its links count from that directory
// (T1475).
var placedAt = regexp.MustCompile(`^<!--\s*lacia:links-from\s+(\S+?)/?\s*-->\s*$`)

// LinksFrom is the repository directory the links of the file at rel (a
// repository path) with the given text count from: the directory the
// draft's mark names, or else the file's own.
func LinksFrom(rel, text string) string {
	lines := strings.SplitN(text, "\n", 6)
	for _, line := range lines[:min(5, len(lines))] {
		if m := placedAt.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			if dir := path.Clean(m[1]); dir != "." && !strings.HasPrefix(dir, "..") && !strings.HasPrefix(dir, "/") {
				return dir
			}
		}
	}
	return path.Dir(rel)
}
