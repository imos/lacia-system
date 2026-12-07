package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/platform"
	"github.com/imos/lacia-system/internal/versions"
)

func versionsHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("LACIA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	return dir
}

// An update puts the new binary as the version in use and keeps the one
// before it; going back by hand also puts it at ~/.lacia/bin/lacia, which
// the server started at login runs.
func TestInstallAndUseVersion(t *testing.T) {
	versionsHome(t)
	s := versions.Store{Dir: home.Versions(os.Getenv)}
	old := filepath.Join(t.TempDir(), "lacia")
	writeFile(t, old, "old")
	first, err := installVersion(old)
	if err != nil {
		t.Fatal(err)
	}
	updated := filepath.Join(t.TempDir(), "lacia")
	writeFile(t, updated, "new")
	second, err := installVersion(updated)
	if err != nil {
		t.Fatal(err)
	}
	if s.Current() != second || s.Previous() != first || !s.Started(second) {
		t.Fatalf("current %q, previous %q, started %v", s.Current(), s.Previous(), s.Started(second))
	}
	if err := useVersion("--previous"); err != nil {
		t.Fatal(err)
	}
	if s.Current() != first || s.Previous() != second {
		t.Errorf("after going back: current %q, previous %q", s.Current(), s.Previous())
	}
	legacy := filepath.Join(home.Dir(os.Getenv), installedBinary)
	if data, _ := os.ReadFile(legacy); string(data) != "old" {
		t.Errorf("%s = %q, want the version gone back to", legacy, data)
	}
	if err := useVersion(second); err != nil || s.Current() != second {
		t.Errorf("use %s: current %q, %v", second, s.Current(), err)
	}
	if err := useVersion("v0-00000000"); err == nil || !strings.Contains(err.Error(), "lacia version list") {
		t.Errorf("use of a missing version: %v", err)
	}
}

// The launcher built beside the binary goes to ~/.local/bin/lacia in place
// of the link there, and stays when the one there is not older.
func TestPlaceLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The fake launchers are scripts beside copies of the test binary,
		// which do not keep working once copied elsewhere.
		t.Skip("the launcher on Windows is tried by TestInstallFromRelease")
	}
	dir := versionsHome(t)
	build := t.TempDir()
	self := filepath.Join(build, "lacia")
	writeFile(t, self, "binary")
	installed := filepath.Join(dir, ".local", "bin", "lacia")
	if ok, err := placeLauncher(self); ok || err != nil {
		t.Fatalf("without a launcher beside: %v, %v", ok, err)
	}
	os.MkdirAll(filepath.Dir(installed), 0o755)
	if err := os.Symlink(self, installed); err != nil {
		t.Fatal(err)
	}
	fakeScript(t, filepath.Join(build, "lacia-launcher"), "#!/bin/sh\necho 1\n")
	if ok, err := placeLauncher(self); !ok || err != nil {
		t.Fatalf("over a link: %v, %v", ok, err)
	}
	if info, err := os.Lstat(installed); err != nil || !info.Mode().IsRegular() || launcherForm(installed) != 1 {
		t.Fatalf("installed launcher: %v, %v", info, err)
	}
	newer := "#!/bin/sh\necho 2\n"
	writeFile(t, installed, newer)
	os.Chmod(installed, 0o755)
	if ok, err := placeLauncher(self); !ok || err != nil {
		t.Fatalf("over a newer one: %v, %v", ok, err)
	}
	if data, _ := os.ReadFile(installed); string(data) != newer {
		t.Errorf("a newer launcher was replaced: %q", data)
	}
	os.Remove(filepath.Join(build, "lacia-launcher"+platform.ExeSuffix))
	if ok, err := placeLauncher(self); !ok || err != nil {
		t.Errorf("a launcher in place, none beside: %v, %v", ok, err)
	}
}
