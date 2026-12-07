package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/effect/disk"
)

// The notifier is built from the source the binary carries, written into
// the tools directory for the build and taken away after it.
func TestNotifierSource(t *testing.T) {
	tools, err := disk.OpenTools(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer tools.Close()
	var seen []string
	err = withNotifierSource(tools, func(dir string) error {
		entries, err := os.ReadDir(dir)
		for _, e := range entries {
			seen = append(seen, e.Name())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(seen, " "); got != "LaciaNotifier.swift brand.png manage.py render-icon.swift" {
		t.Errorf("source = %s", got)
	}
	if _, err := os.Stat(filepath.Join(tools.Path(), "tmp", "notifier")); err == nil {
		t.Error("the source was left behind")
	}
}

// The notifier is an .app, a directory.
func TestNotifierInstalled(t *testing.T) {
	setHome(t, t.TempDir())
	if notifierInstalled() {
		t.Fatal("installed before the app is there")
	}
	os.MkdirAll(notifierApp(), 0o755)
	if !notifierInstalled() {
		t.Error("the app is there, but it is not seen")
	}
}

func TestConnectPreservesTheInstalledNotifier(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.MkdirAll(notifierApp(), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(notifierApp(), "already-installed")
	if err := os.WriteFile(settings, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runSetup([]string{"--connect", "--tasks-repo", home, "--place", "mac",
		"--schedule-device", "desk-device", "--schedule-secret-file", filepath.Join(home, "secret")})
	if err == nil || !strings.Contains(err.Error(), "通知アプリが入っています") {
		t.Fatalf("setup did not stop at the existing installation: %v", err)
	}
	if data, err := os.ReadFile(settings); err != nil || string(data) != "keep" {
		t.Fatalf("the installed app changed: %v", err)
	}
}
