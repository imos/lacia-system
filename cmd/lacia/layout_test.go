package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// layoutHome makes a home in the layout of the versions before: the records
// at ~/git/records with the clone of the source inside them and worktrees
// of it in local/, a mirror, ~/.lacia with its settings, state and logs,
// ~/.config/lacia as a link to ~/.lacia/config, and, when notifier, the
// state of the menu-bar app keeping a copy of the records.
func layoutHome(t *testing.T, notifier bool) string {
	t.Helper()
	h, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", h)
	t.Setenv("LACIA_LABEL", "jp.imoz.lacia.layout-test")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "t")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "t@example.com")
	}
	records, family := filepath.Join(h, "git", "records"), filepath.Join(h, "git", "family")
	for _, dir := range []string{records, family} {
		writeFile(t, filepath.Join(dir, ".lacia", "config.json"), `{"format": 2}`)
		writeFile(t, filepath.Join(dir, ".gitignore"), "/local/\n/.lacia/source/\n")
		layoutGit(t, dir, "init", "-b", "main")
		layoutGit(t, dir, "add", "-A")
		layoutGit(t, dir, "commit", "-m", "init")
		layoutGit(t, dir, "config", "core.hooksPath", filepath.Join(dir, ".git", "hooks"))
	}
	src := filepath.Join(records, ".lacia", "source", "lacia")
	writeFile(t, filepath.Join(src, "README"), "source")
	layoutGit(t, src, "init", "-b", "main")
	layoutGit(t, src, "add", "-A")
	layoutGit(t, src, "commit", "-m", "source")
	layoutGit(t, src, "remote", "add", "origin", "git@github.com:example/lacia-src.git")
	for _, task := range []string{"T1", "T2"} {
		layoutGit(t, src, "worktree", "add", "-b", task, filepath.Join(records, "local", task, "lacia-src"))
	}
	legacy := filepath.Join(h, ".lacia")
	writeFile(t, filepath.Join(legacy, "config", "lacia.conf"), "root = ~/git/records\n\n[shared]\nroot = ~/git/family\nmirror = true\nlabel = 家族\n")
	writeFile(t, filepath.Join(legacy, "state", "waits", "w.json"), "{}")
	writeFile(t, filepath.Join(legacy, "logs", "serve.log"), "log")
	for link, target := range map[string]string{filepath.Join(h, ".config", "lacia"): filepath.Join(legacy, "config"), filepath.Join(legacy, "src"): src} {
		os.MkdirAll(filepath.Dir(link), 0o755)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	if notifier {
		state := notifierState(h)
		writeFile(t, filepath.Join(state, "config.json"), `{"tasks_repo": "`+records+`", "schedule": {"secret_file": "schedule-device.secret"}}`)
		writeFile(t, filepath.Join(state, "accepted.json"), `{"a": 1}`)
		os.Chmod(state, 0o700)
	}
	return h
}

func layoutGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

// tree lists what is in the home, with where each link leads.
func tree(t *testing.T, h string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(h, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.Name() == ".git" && e.IsDir() {
			return filepath.SkipDir
		}
		line := strings.TrimPrefix(path, h)
		if e.Type()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(path)
			line += " -> " + target
		} else if !e.IsDir() {
			data, _ := os.ReadFile(path)
			line += " = " + string(data)
		}
		out = append(out, line)
		return nil
	})
	return out
}

// lacia layout migrate moves the records, the mirror, the clone and the
// files of the tool to their new places, keeps the worktrees joined, and
// --undo puts back what it moved.
func TestLayoutMigrate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windowsでは移しません")
	}
	h := layoutHome(t, true)
	before := tree(t, h)
	ctx := context.Background()
	p, err := planLayout(ctx, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := reportLayout(ctx, &report, p); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, h); !slices.Equal(got, before) {
		t.Fatalf("--check changed the home:\n%s", strings.Join(got, "\n"))
	}
	for _, want := range []string{"つなぎ直す作業ツリー（", h + "/git/records: "} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("--check does not say %q:\n%s", want, report.String())
		}
	}
	if err := migrateLayout(ctx, p); err != nil {
		t.Fatal(err)
	}
	newRoot := filepath.Join(h, "lacia")
	clone := filepath.Join(newRoot, "local", "git", "github.com", "example", "lacia-src")
	settings, _ := os.ReadFile(filepath.Join(h, ".config", "lacia", "lacia.conf"))
	for _, want := range []string{"root = ~/lacia\n", "root = ~/lacia-shared\n", "source = ~/lacia/local/git/github.com/example/lacia-src\n"} {
		if !strings.Contains(string(settings), want) {
			t.Errorf("settings lack %q:\n%s", want, settings)
		}
	}
	for link, want := range map[string]string{
		filepath.Join(h, "git", "records"):                  newRoot,
		filepath.Join(h, ".lacia", "config"):                filepath.Join(h, ".config", "lacia"),
		filepath.Join(h, ".lacia", "state"):                 filepath.Join(newRoot, "local", "runtime", "state"),
		filepath.Join(h, ".lacia", "src"):                   clone,
		filepath.Join(newRoot, ".lacia", "source", "lacia"): clone,
		notifierState(h):                                    filepath.Join(newRoot, "local", "runtime", "agent"),
	} {
		if got, err := os.Readlink(link); err != nil || got != want {
			t.Errorf("%s leads to %q (%v), want %s", link, got, err, want)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(newRoot, "local", "runtime", "agent", "accepted.json")); string(data) != `{"a": 1}` {
		t.Errorf("accepted.json was not moved: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(newRoot, "local", "runtime", "agent", "config.json")); !strings.Contains(string(data), `"tasks_repo": "`+newRoot+`"`) {
		t.Errorf("the notifier keeps the old records: %s", data)
	}
	if hooks := strings.TrimSpace(layoutGit(t, newRoot, "config", "core.hooksPath")); hooks != filepath.Join(newRoot, ".git", "hooks") {
		t.Errorf("hooks at %s", hooks)
	}
	worktrees := layoutGit(t, clone, "worktree", "list", "--porcelain")
	if !strings.Contains(worktrees, "worktree "+filepath.Join(newRoot, "local", "T1", "lacia-src")+"\n") || strings.Contains(worktrees, "prunable") {
		t.Errorf("worktrees not joined:\n%s", worktrees)
	}
	layoutGit(t, filepath.Join(newRoot, "local", "T2", "lacia-src"), "status")
	if again, err := planLayout(ctx, os.Getenv); err != nil || len(again.Steps)+len(again.Repairs) != 0 {
		t.Errorf("a second run would do %+v (%v)", again, err)
	}
	if err := undoLayout(ctx, true); err != nil {
		t.Fatal(err)
	}
	after := slices.DeleteFunc(tree(t, h), func(line string) bool {
		// The journal stays, and so do the directories made for the clone.
		return strings.HasPrefix(line, "/.local") || strings.HasPrefix(line, "/git/records/local/git")
	})
	if !slices.Equal(after, before) {
		t.Errorf("--undo left:\n%s\nwant:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	if worktrees := layoutGit(t, filepath.Join(h, ".lacia", "src"), "worktree", "list", "--porcelain"); strings.Contains(worktrees, "prunable") {
		t.Errorf("worktrees not joined back:\n%s", worktrees)
	}
}

// A place that is taken keeps the lacia where it is; LACIA_HOME refuses.
func TestLayoutMigrateKeeps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windowsでは移しません")
	}
	h := layoutHome(t, false)
	writeFile(t, filepath.Join(h, "lacia", "other"), "")
	p, err := planLayout(context.Background(), os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if p.newRoot != filepath.Join(h, "git", "records") || len(p.kept) == 0 {
		t.Errorf("moves the records to %s; kept %v", p.newRoot, p.kept)
	}
	t.Setenv("LACIA_HOME", filepath.Join(h, ".lacia"))
	if _, err := planLayout(context.Background(), os.Getenv); err == nil {
		t.Error("planned a move under LACIA_HOME")
	}
}
