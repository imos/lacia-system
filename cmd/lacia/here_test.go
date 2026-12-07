package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/agentcli"
	"github.com/imos/lacia-system/internal/home"
)

// A command run in a lacia uses it and the profile that names it; the
// state and logs go in its local/runtime once there is one (T1460).
func TestHerePriorityAndRuntime(t *testing.T) {
	dir, work := homeEnv(t)
	family := filepath.Join(dir, "lacia-shared")
	writeFile(t, filepath.Join(family, ".lacia", "config.json"), `{"format": 2}`+"\n")
	conf := writeFile(t, filepath.Join(dir, ".lacia", "config", "lacia.conf"), "default = work\n[work]\nroot = "+work+"\n[family]\nroot = "+family+"\nmirror = true\n")

	c, err := loadServeConfig(nil)
	if err != nil || c.root != work || *c.str("profile") != "work" || *c.str("state") != filepath.Join(dir, ".lacia", "state") {
		t.Fatalf("outside: root %q profile %q state %q, %v", c.root, *c.str("profile"), *c.str("state"), err)
	}
	t.Chdir(family)
	c, err = loadServeConfig(nil)
	if err != nil || !home.SamePlace(c.root, family) || *c.str("profile") != "family" || c.origin["profile"] != "いまいる場所" {
		t.Fatalf("in the family copy: root %q profile %q (%s), %v", c.root, *c.str("profile"), c.origin["profile"], err)
	}
	// A conversation keeps to its lacia; so does a server given its file.
	t.Setenv("LACIA_TASKS", work)
	if c, err := loadServeConfig(nil); err != nil || *c.str("profile") != "work" {
		t.Fatalf("with LACIA_TASKS: %v", err)
	}
	t.Setenv("LACIA_TASKS", "")
	if c, err := loadServeConfig([]string{"--config", conf}); err != nil || c.root != work {
		t.Fatalf("with --config: %q, %v", c.root, err)
	}

	writeFile(t, filepath.Join(family, "local", "runtime", "state", ".keep"), "")
	if c, err = loadServeConfig(nil); err != nil || !home.SamePlace(*c.str("state"), filepath.Join(family, "local", "runtime", "state")) || !strings.HasPrefix(serveLog(c.root), filepath.Join(c.root, "local", "runtime", "logs")) {
		t.Fatalf("runtime: state %q log %q, %v", *c.str("state"), serveLog(c.root), err)
	}
	if got := mirrorLacias(); len(got) != 1 || got[0] != family {
		t.Errorf("mirrors %v", got)
	}
}

// A lacia moved away is told of, with what to run where it is now, and
// lacia here writes the new place.
func TestMovedAndHere(t *testing.T) {
	dir, work := homeEnv(t)
	conf := writeFile(t, filepath.Join(dir, ".lacia", "config", "lacia.conf"), "root = "+work+"\n")
	moved := filepath.Join(dir, "lacia")
	if err := os.Rename(work, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := findRoot(""); err == nil || !strings.Contains(err.Error(), "lacia here") {
		t.Fatalf("findRoot: %v", err)
	}
	if _, err := loadServeConfig(nil); err == nil || !strings.Contains(err.Error(), "lacia here") {
		t.Fatalf("loadServeConfig: %v", err)
	}
	t.Chdir(moved)
	if err := runHere([]string{"--yes"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(conf)
	if string(data) != "root = ~/lacia\n" {
		t.Errorf("file %q", data)
	}
	t.Chdir(dir)
	if root, err := findRoot(""); err != nil || !home.SamePlace(root, moved) {
		t.Errorf("after lacia here: %q, %v", root, err)
	}
}

func TestHereChange(t *testing.T) {
	dir := t.TempDir()
	here, gone, there := filepath.Join(dir, "here"), filepath.Join(dir, "gone"), dir
	two := "default = work\n[work]\nroot = " + gone + "\n[home]\nroot = " + gone + "-2\n"
	for _, c := range []struct {
		name, file, profile, want, fails string
	}{
		{name: "empty file", file: "", want: "root = " + here + "\n"},
		{name: "common", file: "# note\nroot = " + gone + "\nagents = codex\n", want: "# note\nroot = " + here + "\nagents = codex\n"},
		{name: "already", file: "root = " + here + "\n", want: "root = " + here + "\n"},
		{name: "still there", file: "root = " + there + "\n", fails: "どれもあります"},
		{name: "two gone", file: two, fails: "2件"},
		{name: "profile", file: two, profile: "home", want: "default = work\n[work]\nroot = " + gone + "\n[home]\nroot = " + here + "\n"},
		{name: "profile on the common root", file: "root = " + there + "\n[work]\nagents = codex", profile: "work", want: "root = " + there + "\n[work]\nroot = " + here + "\nagents = codex"},
		{name: "unknown profile", file: two, profile: "x", fails: "ありません"},
	} {
		got, _, err := hereChange(c.file, here, c.profile)
		if c.fails != "" {
			if err == nil || !strings.Contains(err.Error(), c.fails) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// lacia claude keeps Claude Code from reading the CLAUDE.md of a lacia kept
// to be read only.
func TestClaudeSettingsExcludes(t *testing.T) {
	var got struct {
		Excludes []string `json:"claudeMdExcludes"`
	}
	dir := t.TempDir()
	if err := json.Unmarshal([]byte(agentcli.ClaudeSettings("", false, dir)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Excludes) == 0 || got.Excludes[0] != filepath.ToSlash(dir)+"/**" {
		t.Errorf("excludes %v", got.Excludes)
	}
	if strings.Contains(agentcli.ClaudeSettings("", false), "claudeMdExcludes") {
		t.Error("excludes without a mirror")
	}
}
