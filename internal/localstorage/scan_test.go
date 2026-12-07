package localstorage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScanEmptyLocalAndLimit(t *testing.T) {
	root := testRoot(t)
	configDir := filepath.Join(root, ".lacia")
	if err := os.Mkdir(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(configDir, "local-storage.json")
	writeFile(t, config, `{"limit_gib":0.000001}`)
	report, err := Scan(root, "", time.Now())
	if err != nil || !report.Complete || report.LocalBytes != 0 || report.LimitGiB != 0.000001 || len(report.Entries) != 0 {
		t.Fatalf("Scan = %+v, %v", report, err)
	}
	if err = os.Mkdir(filepath.Join(root, "local"), 0755); err != nil {
		t.Fatal(err)
	}
	// Larger than what NTFS keeps inside its own records.
	writeFile(t, filepath.Join(root, "local", "data"), strings.Repeat("x", 64<<10))
	report, err = Scan(root, "", time.Now())
	if err != nil || !report.Complete || !report.ExceedsLimit {
		t.Fatalf("Scan with data = %+v, %v", report, err)
	}
	for _, value := range []string{`{"limit_gib":false}`, `{"limit_gib":null}`, `{"limit_gib":0}`, `{"limit_gib":1e999}`, `null`} {
		writeFile(t, config, value)
		if _, err := Scan(root, "", time.Now()); err == nil {
			t.Errorf("Scan accepted %s", value)
		}
	}
}

// The whole lacia counts against the limit, and the places a cleaning
// leaves are marked (T1460).
func TestScanWholeLaciaAndKept(t *testing.T) {
	root := testRoot(t)
	big := strings.Repeat("x", 64<<10)
	for _, dir := range []string{"areas", "local/lacia-src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(root, "areas", "notes"), big)
	if err := os.MkdirAll(filepath.Join(root, "local", "runtime", "state"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "local", "runtime", "state", "x"), big)
	writeFile(t, filepath.Join(root, "local", "lacia-src", "x"), big)
	report, err := Scan(root, filepath.Join("local", "lacia-src"), time.Now())
	if err != nil || report.Bytes < report.LocalBytes+64<<10 || len(report.Entries) != 2 {
		t.Fatalf("Scan = %+v, %v", report, err)
	}
	kept := map[string]string{}
	for _, e := range report.Entries {
		kept[e.Name] = e.Keep
	}
	if kept["runtime"] != keepRuntime || kept["lacia-src"] != keepSource || len(report.Kept) != 2 {
		t.Errorf("kept %v %+v", kept, report.Kept)
	}
}

func TestScanRejectsLinkedRootAndLocal(t *testing.T) {
	root := testRoot(t)
	if err := os.Mkdir(filepath.Join(root, "repo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "repo"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(filepath.Join(root, "link"), "", time.Now()); err == nil {
		t.Fatal("accepted a linked repository")
	}
	if err := os.Symlink(filepath.Join(root, "repo"), filepath.Join(root, "local")); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(root, "", time.Now()); err == nil {
		t.Fatal("accepted a linked local directory")
	}
}

func testRoot(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
