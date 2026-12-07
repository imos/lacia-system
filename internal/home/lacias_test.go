package home

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMirrorRefusal(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir}
	getenv := func(k string) string { return env[k] }
	work, family := filepath.Join(dir, "lacia"), filepath.Join(dir, "lacia-shared")
	for _, root := range []string{work, family} {
		if err := os.MkdirAll(filepath.Join(root, ".lacia"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".lacia", "config.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	settings := Settings(getenv).User
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	conf := "root = ~/lacia\n\n[family]\nroot = ~/lacia-shared\nmirror = true\nlabel = 家族\nmirror-every = 10m\n"
	if err := os.WriteFile(settings, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	lacias := Lacias(getenv, settings)
	if len(lacias) != 2 || lacias[0].Root != work || lacias[0].Mirror || lacias[1] != (Lacia{Name: "family", Root: family, Mirror: true, Label: "家族", Every: "10m"}) {
		t.Fatalf("lacias = %+v", lacias)
	}
	inside := filepath.Join(family, "areas")
	for _, c := range []struct {
		dir     string
		args    []string
		tasks   string
		refused bool
	}{
		{inside, []string{"claude"}, "", true},
		{inside, []string{"codex", "--here"}, work, true},
		{inside, []string{"task", "note", "T1", "x"}, "", true},
		{inside, []string{"task"}, "", true},
		{inside, []string{"serve"}, "", true},
		{inside, []string{"task", "show", "T1"}, "", false},
		{inside, []string{"rules"}, "", false},
		{inside, nil, "", false},
		// A conversation of the usual lacia, or a command given it, writes there.
		{inside, []string{"task", "note", "T1", "x"}, work, false},
		{inside, []string{"task", "note", "--root", work, "T1", "x"}, "", false},
		{work, []string{"claude"}, "", false},
		{dir, []string{"task", "note", "T1", "x"}, "", false},
	} {
		env["LACIA_TASKS"] = c.tasks
		err := MirrorRefusal(getenv, c.dir, c.args)
		if (err != nil) != c.refused {
			t.Errorf("%s %v (LACIA_TASKS=%q): %v", c.dir, c.args, c.tasks, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "家族") || !strings.Contains(err.Error(), work)) {
			t.Errorf("the refusal does not tell the lacia or where to go: %v", err)
		}
	}
}

func TestSamePlace(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	other := filepath.Join(dir, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{real, real, true},
		{real, filepath.Join(dir, ".", "other", "..", "real"), true},
		{real, link, true},
		{real, other, false},
		{missing, filepath.Join(dir, "x", "..", "missing"), true},
		{missing, real, false},
	} {
		if got := SamePlace(c.a, c.b); got != c.want {
			t.Errorf("SamePlace(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
