package versions

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/fakecmd"
	"github.com/imos/lacia-system/internal/platform"
)

// As "lacia", the test binary is a launcher that runs until its input ends.
func TestMain(m *testing.M) {
	if fakecmd.Name() == "lacia" {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func store(t *testing.T) *disk.Dir {
	t.Helper()
	d, err := disk.OpenVersions(filepath.Join(t.TempDir(), "lacia"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func binary(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lacia")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// A version is named by its label and its content, switching moves the
// current one to previous, and the same binary put again changes nothing.
func TestAddAndUse(t *testing.T) {
	d := store(t)
	s := Store{Dir: d.Path()}
	one, err := Add(d, "v0.1.0", binary(t, "one"))
	if err != nil || !strings.HasPrefix(one, "v0.1.0-") || len(one) != len("v0.1.0-")+8 {
		t.Fatalf("Add = %q, %v", one, err)
	}
	if err := Use(d, one); err != nil {
		t.Fatal(err)
	}
	two, err := Add(d, "abc（未コミット）", binary(t, "two"))
	if err != nil || !strings.HasPrefix(two, "abc-") {
		t.Fatalf("Add of a label with other letters = %q, %v", two, err)
	}
	if err := Use(d, two); err != nil {
		t.Fatal(err)
	}
	if s.Current() != two || s.Previous() != one {
		t.Errorf("current %q, previous %q; want %q, %q", s.Current(), s.Previous(), two, one)
	}
	again, _ := Add(d, "abc", binary(t, "two"))
	if err := Use(d, again); err != nil || s.Current() != two || s.Previous() != one {
		t.Errorf("the same binary again: current %q, previous %q, %v", s.Current(), s.Previous(), err)
	}
	if err := Use(d, "v9-00000000"); err == nil {
		t.Error("Use of a version that is not there succeeded")
	}
	if data, _ := os.ReadFile(s.Binary(two)); string(data) != "two" {
		t.Errorf("binary of %s = %q", two, data)
	}
}

// The mark and the attempts are kept per version, and Use starts a
// version afresh.
func TestStartedAndAttempts(t *testing.T) {
	d := store(t)
	s := Store{Dir: d.Path()}
	name, _ := Add(d, "v1", binary(t, "x"))
	for range 2 {
		if err := Attempt(d, name); err != nil {
			t.Fatal(err)
		}
	}
	// Starts within Grace may still put the mark, and are not counted yet.
	if s.Attempts(name) != 0 {
		t.Errorf("attempts within grace %d", s.Attempts(name))
	}
	defer func(g time.Duration) { Grace = g }(Grace)
	Grace = 0
	if s.Attempts(name) != 2 || s.Started(name) {
		t.Errorf("attempts %d, started %v", s.Attempts(name), s.Started(name))
	}
	// The count a launcher of the first form wrote still counts.
	if err := d.WriteFile(filepath.Join("versions", name, attemptsFile), []byte("2\n"), 0o644); err != nil || s.Attempts(name) != 2 {
		t.Errorf("first form: attempts %d, %v", s.Attempts(name), err)
	}
	if err := Use(d, name); err != nil || s.Attempts(name) != 0 {
		t.Errorf("after Use: attempts %d, %v", s.Attempts(name), err)
	}
	MarkStarted(d.Path(), name)
	MarkStarted(d.Path(), "not-there")
	if !s.Started(name) || s.Started("not-there") {
		t.Errorf("started %v, a missing version %v", s.Started(name), s.Started("not-there"))
	}
}

// Prune keeps Keep versions, the current and the previous among them even
// when they are the oldest.
func TestPrune(t *testing.T) {
	d := store(t)
	s := Store{Dir: d.Path()}
	var names []string
	for i := range 8 {
		name, err := Add(d, "v1", binary(t, strings.Repeat("x", i+1)))
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(time.Duration(i-10) * time.Hour)
		os.Chtimes(s.Binary(name), at, at)
		names = append(names, name)
	}
	Use(d, names[1])
	Use(d, names[0])
	Prune(d)
	var left []string
	for _, e := range s.List() {
		left = append(left, e.Name)
	}
	want := []string{names[7], names[6], names[5], names[1], names[0]}
	if strings.Join(left, " ") != strings.Join(want, " ") {
		t.Errorf("left %v, want %v", left, want)
	}
}

// On Windows, a running launcher is renamed out of the way, a new one takes
// its name, and the old one is removed once it no longer runs. Elsewhere
// the rename over it is enough.
func TestReplaceRunningLauncher(t *testing.T) {
	dir := t.TempDir()
	path := fakecmd.Install(t, dir, "lacia")
	cmd := exec.Command(path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	d, err := disk.OpenTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	name := filepath.Base(path)
	if err := SetAside(d, name); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteFile(name, []byte("new"), 0o755); err != nil {
		t.Fatalf("a new launcher over the running one: %v", err)
	}
	RemoveSetAside(d)
	aside := filepath.Join(dir, asideName+platform.ExeSuffix)
	_, err = os.Stat(aside)
	if running := err == nil; running != (platform.ExeSuffix != "") {
		t.Errorf("the launcher set aside is there while it runs: %v", running)
	}
	stdin.Close()
	cmd.Wait()
	RemoveSetAside(d)
	if _, err := os.Stat(aside); err == nil {
		t.Error("the launcher set aside stays after it ended")
	}
	if data, _ := os.ReadFile(path); string(data) != "new" {
		t.Errorf("launcher = %q", data)
	}
}

// A conversation is handed the launcher, not the version it started from,
// as an update may remove that version while the conversation runs (T1467).
func TestLasting(t *testing.T) {
	d := store(t)
	name, err := Add(d, "v1", binary(t, "one"))
	if err != nil {
		t.Fatal(err)
	}
	version := Store{Dir: d.Path()}.Binary(name)
	launcher := filepath.Join(t.TempDir(), "lacia"+platform.ExeSuffix)
	elsewhere := binary(t, "built by hand")

	if got := Lasting(version, d.Path(), launcher); got != version {
		t.Errorf("without a launcher, Lasting = %s, want the version %s", got, version)
	}
	if err := os.WriteFile(launcher, []byte("launcher"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Lasting(version, d.Path(), launcher); got != launcher {
		t.Errorf("Lasting = %s, want the launcher %s", got, launcher)
	}
	if got := Lasting(elsewhere, d.Path(), launcher); got != elsewhere {
		t.Errorf("for a binary outside the store, Lasting = %s, want itself", got)
	}
}
