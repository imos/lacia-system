package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/fakecmd"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/platform"
	"github.com/imos/lacia-system/internal/versions"
)

// The test binary stands in for both programs: under ~/.local/bin it is the
// launcher, and as lacia elsewhere it is a binary that marks its version
// started, as lacia does, prints its arguments and exits with FAKE_EXIT.
func TestMain(m *testing.M) {
	if fakecmd.Name() == "lacia" {
		self, _ := os.Executable()
		if filepath.Base(filepath.Dir(self)) == "bin" {
			main()
			os.Exit(0)
		}
		if name := os.Getenv(versions.LaunchedEnv); name != "" {
			versions.MarkStarted(home.Versions(os.Getenv), name)
		}
		fmt.Println("body " + strings.Join(os.Args[1:], " "))
		code, _ := strconv.Atoi(os.Getenv("FAKE_EXIT"))
		os.Exit(code)
	}
	os.Exit(m.Run())
}

type machine struct {
	home  string
	store versions.Store
	d     *disk.Dir
}

func newMachine(t *testing.T) machine {
	t.Helper()
	h := t.TempDir()
	dir := filepath.Join(h, ".local", "state", "lacia")
	d, err := disk.OpenVersions(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return machine{home: h, store: versions.Store{Dir: dir}, d: d}
}

func (m machine) getenv(name string) string {
	if name == "HOME" || name == "USERPROFILE" {
		return m.home
	}
	return ""
}

// add puts a version and makes it the one in use, as lacia setup does.
func (m machine) add(t *testing.T, content string, started bool) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "lacia")
	if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	name, err := versions.Add(m.d, "v1", file)
	if err == nil {
		err = versions.Use(m.d, name)
	}
	if err != nil {
		t.Fatal(err)
	}
	if started {
		versions.MarkStarted(m.store.Dir, name)
	}
	return name
}

// starter stands in for starting a binary: it records the path and the
// version named to it, and fails for the paths in broken.
type starter struct {
	started []string
	broken  []string
}

func (s *starter) start(path string, _, env []string) error {
	name := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, versions.LaunchedEnv+"="); ok {
			name = v
		}
	}
	s.started = append(s.started, filepath.Base(filepath.Dir(path))+":"+name)
	if slices.Contains(s.broken, path) {
		return errors.New("exec format error")
	}
	return nil
}

func TestLaunchCurrent(t *testing.T) {
	m := newMachine(t)
	m.add(t, "old", true)
	current := m.add(t, "new", true)
	var out bytes.Buffer
	s := &starter{}
	if code := launch(&out, m.getenv, nil, s.start); code != 0 || out.Len() > 0 {
		t.Errorf("code %d, output %q", code, out.String())
	}
	if want := []string{current + ":" + current}; !slices.Equal(s.started, want) {
		t.Errorf("started %v, want %v", s.started, want)
	}
}

// A version that cannot be started at all falls back, for this run, to
// the previous one, and the person is told.
func TestLaunchBrokenFallsBack(t *testing.T) {
	m := newMachine(t)
	previous := m.add(t, "old", true)
	current := m.add(t, "broken", true)
	var out bytes.Buffer
	s := &starter{broken: []string{m.store.Binary(current)}}
	if code := launch(&out, m.getenv, nil, s.start); code != 0 {
		t.Errorf("code %d", code)
	}
	if want := []string{current + ":" + current, previous + ":" + previous}; !slices.Equal(s.started, want) {
		t.Errorf("started %v, want %v", s.started, want)
	}
	if !strings.Contains(out.String(), current+"を起動できなかったので、"+previous+"で起動します") {
		t.Errorf("output %q", out.String())
	}
}

// A new version that never marks itself started is tried MaxAttempts
// times; the next start goes back to the previous version for good.
func TestLaunchRollsBackAfterAttempts(t *testing.T) {
	defer func(g time.Duration) { versions.Grace = g }(versions.Grace)
	versions.Grace = 0
	m := newMachine(t)
	previous := m.add(t, "old", true)
	current := m.add(t, "never starts", false)
	s := &starter{}
	var out bytes.Buffer
	for range versions.MaxAttempts {
		launch(&out, m.getenv, nil, s.start)
	}
	if m.store.Current() != current || m.store.Attempts(current) != versions.MaxAttempts || out.Len() > 0 {
		t.Fatalf("after %d tries: current %q, attempts %d, output %q", versions.MaxAttempts, m.store.Current(), m.store.Attempts(current), out.String())
	}
	s.started = nil
	if code := launch(&out, m.getenv, nil, s.start); code != 0 {
		t.Errorf("code %d", code)
	}
	if m.store.Current() != previous || m.store.Previous() != current {
		t.Errorf("current %q, previous %q; want %q, %q", m.store.Current(), m.store.Previous(), previous, current)
	}
	if want := []string{previous + ":" + previous}; !slices.Equal(s.started, want) {
		t.Errorf("started %v, want %v", s.started, want)
	}
	if !strings.Contains(out.String(), "3回続けて起動しなかったので") || !strings.Contains(out.String(), "lacia version use "+current) {
		t.Errorf("output %q", out.String())
	}
	// Chosen again by hand, the version has its tries afresh.
	if err := versions.Use(m.d, current); err != nil || m.store.Attempts(current) != 0 || m.store.Current() != current {
		t.Errorf("by hand: current %q, attempts %d, %v", m.store.Current(), m.store.Attempts(current), err)
	}
}

// Starts of a new version at once, before any has put the mark, are not
// taken for starts that failed (T1460).
func TestLaunchAtOnceKeepsVersion(t *testing.T) {
	m := newMachine(t)
	m.add(t, "old", true)
	current := m.add(t, "slow to mark", false)
	s := &starter{}
	var out bytes.Buffer
	for range versions.MaxAttempts + 2 {
		launch(&out, m.getenv, nil, s.start)
	}
	if m.store.Current() != current || out.Len() > 0 {
		t.Errorf("current %q, output %q", m.store.Current(), out.String())
	}
}

// A version in use whose binary is gone gives way to the previous one, and
// the person is told.
func TestLaunchMissingCurrent(t *testing.T) {
	m := newMachine(t)
	previous := m.add(t, "old", true)
	current := m.add(t, "new", true)
	os.Remove(m.store.Binary(current))
	var out bytes.Buffer
	s := &starter{}
	if code := launch(&out, m.getenv, nil, s.start); code != 0 || !slices.Equal(s.started, []string{previous + ":" + previous}) {
		t.Errorf("code %d, started %v", code, s.started)
	}
	if !strings.Contains(out.String(), "使うバージョン（"+current+"）の実行ファイルがないので、"+previous+"で起動します") {
		t.Errorf("output %q", out.String())
	}
}

// Without versions, the binary of the place before them is started; with
// none at all, the line that puts lacia back is shown.
func TestLaunchWithoutVersions(t *testing.T) {
	m := newMachine(t)
	var out bytes.Buffer
	s := &starter{}
	if code := launch(&out, m.getenv, nil, s.start); code != 1 || len(s.started) != 0 {
		t.Errorf("code %d, started %v", code, s.started)
	}
	if !strings.Contains(out.String(), "レイシアの本体が見つかりません") || !strings.Contains(out.String(), "install.") {
		t.Errorf("output %q", out.String())
	}
	legacy := filepath.Join(m.home, ".lacia", "bin", "lacia"+platform.ExeSuffix)
	os.MkdirAll(filepath.Dir(legacy), 0o755)
	os.WriteFile(legacy, []byte("legacy"), 0o755)
	out.Reset()
	if code := launch(&out, m.getenv, nil, s.start); code != 0 || !slices.Equal(s.started, []string{"bin:"}) || out.Len() > 0 {
		t.Errorf("code %d, started %v, output %q", code, s.started, out.String())
	}
}

func TestStatus(t *testing.T) {
	t.Chdir(t.TempDir())
	m := newMachine(t)
	previous := m.add(t, "old", true)
	current := m.add(t, "new", false)
	config := filepath.Join(m.home, ".config", "lacia")
	os.MkdirAll(config, 0o755)
	os.WriteFile(filepath.Join(config, "lacia.conf"), []byte("root = /common\ndefault = work\n\n[work]\nroot = /work\n[home]\nroot = /home\n"), 0o644)
	var out bytes.Buffer
	status(&out, m.getenv)
	for _, want := range []string{
		"使うバージョン: " + current + "（まだ起動を確かめていません。試した回数 0）",
		"1つ前のバージョン: " + previous + "（起動を確かめました）",
		"記録の場所: /work（プロファイル work）",
		"これまでの場所の実行ファイル: ",
		// /work is not there, as after the lacia was moved.
		"見つかりません。レイシアを移した場合は、新しい場所でlacia hereを実行してください",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, out.String())
		}
	}
	// In a lacia, the launcher tells that one, as the binary uses it.
	here := filepath.Join(m.home, "lacia-shared")
	os.MkdirAll(filepath.Join(here, ".lacia"), 0o755)
	os.WriteFile(filepath.Join(here, ".lacia", "config.json"), []byte("{}"), 0o644)
	os.MkdirAll(filepath.Join(here, "areas"), 0o755)
	t.Chdir(filepath.Join(here, "areas"))
	out.Reset()
	status(&out, m.getenv)
	if real, _ := filepath.EvalSymlinks(here); !strings.Contains(out.String(), "記録の場所: "+real+"（いまいる場所のレイシアです）") && !strings.Contains(out.String(), "記録の場所: "+here+"（") {
		t.Errorf("status in a lacia:\n%s", out.String())
	}
	if p, root := records(filepath.Join(config, "lacia.conf"), "home"); p != "home" || root != "/home" {
		t.Errorf("records for LACIA_PROFILE=home: %q, %q", p, root)
	}
}

// The launcher runs as a program: the binary gets the arguments, marks its
// version started, and its exit code comes back, on Windows through the
// launcher that waited for it.
func TestLauncherRuns(t *testing.T) {
	m := newMachine(t)
	launcher := fakecmd.Install(t, filepath.Join(m.home, ".local", "bin"), "lacia")
	body := fakecmd.Install(t, t.TempDir(), "lacia")
	name, err := versions.Add(m.d, "v1", body)
	if err == nil {
		err = versions.Use(m.d, name)
	}
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(launcher, "task", "list")
	cmd.Env = append(os.Environ(), "HOME="+m.home, "USERPROFILE="+m.home, "XDG_STATE_HOME=", "FAKE_EXIT=3")
	out, err := cmd.Output()
	if code, _ := err.(*exec.ExitError); code == nil || code.ExitCode() != 3 || string(out) != "body task list\n" {
		t.Errorf("err %v, output %q", err, out)
	}
	if !m.store.Started(name) {
		t.Error("the version is not marked started")
	}
	// In a mirror, the launcher refuses a conversation before any binary
	// runs, so that an older one put back cannot start it either.
	family := filepath.Join(m.home, "family")
	os.MkdirAll(filepath.Join(family, ".lacia"), 0o755)
	os.WriteFile(filepath.Join(family, ".lacia", "config.json"), []byte("{}"), 0o644)
	os.MkdirAll(filepath.Join(m.home, ".config", "lacia"), 0o700)
	os.WriteFile(filepath.Join(m.home, ".config", "lacia", "lacia.conf"), []byte("[family]\nroot = ~/family\nmirror = true\n"), 0o600)
	cmd = exec.Command(launcher, "claude")
	cmd.Dir = family
	cmd.Env = append(os.Environ(), "HOME="+m.home, "USERPROFILE="+m.home, "XDG_STATE_HOME=", "XDG_CONFIG_HOME=", "LACIA_TASKS=", "LACIA_CONFIG=")
	refused, err := cmd.CombinedOutput()
	if err == nil || strings.Contains(string(refused), "body") || !strings.Contains(string(refused), "読むためだけのレイシア（family）") {
		t.Errorf("claude in a mirror: %v, %q", err, refused)
	}
	status, err := exec.Command(launcher, "--launcher-version").Output()
	if err != nil || strings.TrimSpace(string(status)) != strconv.Itoa(launcherVersion) {
		t.Errorf("--launcher-version: %q, %v", status, err)
	}
}
