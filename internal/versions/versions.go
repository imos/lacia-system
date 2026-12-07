// Package versions keeps the versions of the binary under
// ~/.local/state/lacia (home.Versions), and the names of the one in use
// (current) and the one before it (previous). The launcher at
// ~/.local/bin/lacia reads them to start a version; lacia setup puts a new
// one and switches to it by renaming the file that names it
// (docs/design/install.md).
package versions

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/platform"
)

const (
	// LaunchedEnv names, to the binary the launcher starts, the version it
	// is; the binary marks the version as started (MarkStarted).
	LaunchedEnv = "LACIA_LAUNCHED_VERSION"
	// MaxAttempts is how many starts of a version without its mark the
	// launcher allows before it goes back to the previous version. Only
	// the starts that had Grace to put the mark count.
	MaxAttempts = 3
	// Keep is how many versions are kept, the current and the previous
	// among them.
	Keep = 5

	currentFile  = "current"
	previousFile = "previous"
	startedFile  = "started"
	attemptsFile = "attempts"
	// asideName is what a running launcher on Windows is renamed to before
	// a new one takes its place; the launcher removes it when it next runs.
	asideName = "lacia.old"
)

// Grace is how long a start has to put the mark before it counts as one
// that failed. Several conversations may start a new version at once, and
// each start is counted before any of them has put the mark; counting
// those would go back to the previous version for a version that works.
var Grace = 30 * time.Second

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Store reads the versions in Dir. It writes nothing.
type Store struct{ Dir string }

// Current and Previous are the names in the files of those names, or ""
// when a file is missing or names nothing that could be a version.
func (s Store) Current() string  { return s.readName(currentFile) }
func (s Store) Previous() string { return s.readName(previousFile) }

func (s Store) readName(file string) string {
	data, err := os.ReadFile(filepath.Join(s.Dir, file))
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(data))
	if !validName.MatchString(name) {
		return ""
	}
	return name
}

// Binary is the path of the binary of the version.
func (s Store) Binary(name string) string {
	return filepath.Join(s.Dir, "versions", name, "lacia"+platform.ExeSuffix)
}

// Has reports whether the version has its binary.
func (s Store) Has(name string) bool {
	if !validName.MatchString(name) {
		return false
	}
	info, err := os.Stat(s.Binary(name))
	return err == nil && info.Mode().IsRegular()
}

// Started reports whether the version has run once from the launcher, or
// was put by lacia setup running as itself.
func (s Store) Started(name string) bool {
	_, err := os.Stat(filepath.Join(s.Dir, "versions", name, startedFile))
	return err == nil
}

// Attempts is how many times the launcher tried to start the version,
// before it was marked started, at least Grace ago. The file has the time
// of each start, one a line; a launcher of the first form wrote one count.
func (s Store) Attempts(name string) int {
	data, err := os.ReadFile(filepath.Join(s.Dir, "versions", name, attemptsFile))
	if err != nil {
		return 0
	}
	settled := time.Now().Add(-Grace).Unix()
	count := 0
	for _, line := range strings.Fields(string(data)) {
		n, _ := strconv.ParseInt(line, 10, 64)
		switch {
		case n < 1_000_000_000:
			count += int(max(n, 0))
		case n <= settled:
			count++
		}
	}
	return count
}

// Entry is a version in the store.
type Entry struct {
	Name    string
	Placed  time.Time
	Started bool
}

// List gives the versions that have a binary, the newest first.
func (s Store) List() []Entry {
	items, _ := os.ReadDir(filepath.Join(s.Dir, "versions"))
	var list []Entry
	for _, item := range items {
		name := item.Name()
		if !item.IsDir() || !s.Has(name) {
			continue
		}
		info, err := os.Stat(s.Binary(name))
		if err != nil {
			continue
		}
		list = append(list, Entry{Name: name, Placed: info.ModTime(), Started: s.Started(name)})
	}
	slices.SortFunc(list, func(a, b Entry) int { return b.Placed.Compare(a.Placed) })
	return list
}

// Name is the name a binary takes in the store: its label (the release, or
// the commit it was built from) and the start of its SHA-256, so that two
// builds of one label do not take each other's place.
func Name(label, binary string) (string, error) {
	f, err := os.Open(binary)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%sを読めませんでした: %w", binary, err)
	}
	label = strings.Map(func(r rune) rune {
		if r < 0x80 && validName.MatchString("a"+string(r)) {
			return r
		}
		return -1
	}, label)
	if label == "" || !validName.MatchString(label) {
		label = "dev"
	}
	return label + "-" + hex.EncodeToString(h.Sum(nil))[:8], nil
}

// Add copies binary into the store under its name, unless a version of
// that name is there already, and returns the name.
func Add(d *disk.Dir, label, binary string) (string, error) {
	name, err := Name(label, binary)
	if err != nil {
		return "", err
	}
	s := Store{Dir: d.Path()}
	if s.Has(name) {
		return name, nil
	}
	f, err := os.Open(binary)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return name, d.WriteFrom(filepath.Join("versions", name, "lacia"+platform.ExeSuffix), f, 0o755)
}

// Use makes name the current version and the current one, if it is
// another, the previous. The version starts with no failed attempts.
func Use(d *disk.Dir, name string) error {
	if !(Store{Dir: d.Path()}).Has(name) {
		return fmt.Errorf("バージョン%sは、%sにありません。lacia version listで、置いてあるバージョンを見られます", name, filepath.Join(d.Path(), "versions"))
	}
	if err := d.Remove(filepath.Join("versions", name, attemptsFile)); err != nil {
		return err
	}
	current := Store{Dir: d.Path()}.Current()
	if current == name {
		return nil
	}
	if current != "" {
		if err := d.WriteFile(previousFile, []byte(current+"\n"), 0o644); err != nil {
			return err
		}
	}
	return d.WriteFile(currentFile, []byte(name+"\n"), 0o644)
}

// Lasting is the path that keeps starting lacia after updates, for what a
// run hands to programs that outlive it: the PATH, LACIA_BIN, the hooks and
// the small commands of a conversation. When self is a version in the store
// at dir and the launcher is in place, it is the launcher; otherwise self.
// An update removes the versions beyond Keep, and a conversation that still
// named one of them by its path could no longer run lacia (T1467).
func Lasting(self, dir, launcher string) string {
	real := func(path string) string {
		if r, err := filepath.EvalSymlinks(path); err == nil {
			return r
		}
		return filepath.Clean(path)
	}
	if !disk.Within(real(filepath.Join(dir, "versions")), real(self)) {
		return self
	}
	if info, err := os.Stat(launcher); err != nil || !info.Mode().IsRegular() {
		return self
	}
	return launcher
}

// MarkStarted puts the mark that the version ran. The binary the launcher
// started calls it with the name in LaunchedEnv; it fails quietly, as a
// command must run even where it cannot write.
func MarkStarted(dir, name string) {
	s := Store{Dir: dir}
	if !s.Has(name) || s.Started(name) {
		return
	}
	d, err := disk.OpenVersions(dir)
	if err != nil {
		return
	}
	defer d.Close()
	d.WriteFile(filepath.Join("versions", name, startedFile), nil, 0o644)
}

// Attempt counts a start of a version that has no mark yet, by its time.
// Starts at once each add their own line.
func Attempt(d *disk.Dir, name string) error {
	return d.Append(filepath.Join("versions", name, attemptsFile), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
}

// Prune removes the versions beyond Keep, the oldest first, never the
// current or the previous one. A binary that is running on Windows cannot
// be removed; it is tried again next time.
func Prune(d *disk.Dir) {
	s := Store{Dir: d.Path()}
	keep := []string{s.Current(), s.Previous()}
	left := Keep - 2
	for _, e := range s.List() {
		if slices.Contains(keep, e.Name) {
			continue
		}
		if left > 0 {
			left--
			continue
		}
		d.RemoveAll(filepath.Join("versions", e.Name))
	}
}

// RemoveSetAside removes the launchers SetAside moved away, which are no
// longer running once a new launcher runs. One still running stays.
func RemoveSetAside(d *disk.Dir) {
	items, _ := os.ReadDir(d.Path())
	for _, item := range items {
		if strings.HasPrefix(item.Name(), asideName) && strings.HasSuffix(item.Name(), platform.ExeSuffix) {
			d.Remove(item.Name())
		}
	}
}
