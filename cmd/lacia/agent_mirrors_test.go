package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/agent"
)

func TestMirrorLaciasAreKeptAndRefuseWrites(t *testing.T) {
	dir, root := homeEnv(t)
	family := filepath.Join(dir, "family")
	writeFile(t, filepath.Join(family, ".lacia", "config.json"), `{"format": 2}`+"\n")
	conf := filepath.Join(dir, ".config", "lacia", "lacia.conf")
	writeFile(t, conf, "root = ~/records\n\n[family]\nroot = ~/family\nmirror = true\nlabel = 家族\n\n[fast]\nroot = ~/fast\nmirror = true\nmirror-every = 10m\n")

	kept := keptLacias(conf, root)
	if len(kept) != 2 || kept[0] != (agent.Kept{Name: "family", Label: "家族", Dir: family, Every: agent.KeepEvery}) || kept[1].Every != 10*time.Minute {
		t.Fatalf("kept = %+v", kept)
	}
	if got := keptLacias(conf, family); len(got) != 1 || got[0].Name != "fast" {
		t.Fatalf("the agent's own lacia was kept as a mirror: %+v", got)
	}

	alerted := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	status := map[string]agent.KeptState{"family": {Failures: 3, Since: alerted.Add(-time.Hour), Alerted: alerted}, "fast": {Failures: 2}}
	notices := mirrorNotices(kept, status, "http://127.0.0.1:10148/", "worker.log")
	if len(notices) != 1 || notices[0].Kind != "sync" || !strings.HasPrefix(notices[0].ID, "sync-mirror-family-") ||
		!strings.Contains(notices[0].Title, "家族") || notices[0].URL != "http://127.0.0.1:10148/" || notices[0].Fire != float64(alerted.Unix()+2) {
		t.Fatalf("notices = %+v", notices)
	}

	// A mirror is read from its own files, not from the server of another lacia.
	t.Setenv("LACIA_API", "http://127.0.0.1:1")
	if api := apiForRoot(family); api != "" {
		t.Fatalf("a mirror is read from %q", api)
	}
	if api := apiForRoot(root); api == "" {
		t.Fatal("the usual lacia lost its server")
	}

	// The binary refuses, as the launcher does, to write in the mirror.
	t.Chdir(family)
	if err := run([]string{"task", "note", "T1", "x"}); err == nil || !strings.Contains(err.Error(), "読むためだけのレイシア（家族）") {
		t.Fatalf("run in the mirror: %v", err)
	}
}

func TestAgentStateMovesWithLocalRuntime(t *testing.T) {
	_, root := homeEnv(t)
	if got := agentState("/given", root); got != "/given" {
		t.Fatalf("without local/runtime: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "local", "runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := agentState("/given", root); got != filepath.Join(root, "local", "runtime", "agent") {
		t.Fatalf("with local/runtime: %s", got)
	}
}
