package calendar

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/imos/lacia-system/internal/effect/disk"
)

func TestSnapshotStateKeepsTheNewest(t *testing.T) {
	prevScope := Scope
	Scope = nil
	t.Cleanup(func() { Scope = prevScope })
	root := t.TempDir()
	state, err := disk.OpenTools(filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	path := filepath.Join(root, "state", "calendar", "snapshot.json")
	candidate := func(stamp string, count int) []byte {
		events := []obj{}
		for i := range count {
			events = append(events, obj{
				"id": fmt.Sprint(i), "title": "会議",
				"start": obj{"dateTime": "2026-11-11T09:00:00+09:00"},
				"end":   obj{"dateTime": "2026-11-11T10:00:00+09:00"},
			})
		}
		snapshot := fixture(events...)
		snapshot["updated_at"], source(snapshot, 0)["updated_at"] = stamp, stamp
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	check := func(count int, status string) {
		t.Helper()
		snapshot, err := Load(path)
		if err != nil || len(snapshot.Sources) != 1 {
			t.Fatalf("snapshot: %+v, %v", snapshot, err)
		}
		source := snapshot.Sources[0]
		if len(source.Events) != count || source.Status != status {
			t.Fatalf("count = %d, status = %q", len(source.Events), source.Status)
		}
	}
	s := &SnapshotState{Dir: state, Name: "calendar/snapshot.json"}
	for _, invalid := range [][]byte{[]byte("{"), []byte("{}"), []byte("null")} {
		if err := s.Publish(invalid); err == nil {
			t.Fatalf("%q was accepted", invalid)
		}
	}
	if err := s.Publish(candidate("2026-11-10T06:00:00+09:00", 8)); err != nil {
		t.Fatal(err)
	}
	check(8, "ok")
	// After a restart, an older snapshot does not replace the newer one.
	s = &SnapshotState{Dir: state, Name: "calendar/snapshot.json"}
	if err := s.Publish(candidate("2026-11-10T05:00:00+09:00", 1)); err != nil {
		t.Fatal(err)
	}
	check(8, "ok")
	if err := s.Publish(candidate("2026-11-10T06:20:00+09:00", 0)); err != nil {
		t.Fatal(err)
	}
	check(0, "ok")
}
