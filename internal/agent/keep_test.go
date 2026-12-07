package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
)

func TestKeeperCountsFailuresInARow(t *testing.T) {
	dir := t.TempDir()
	family := filepath.Join(dir, "family")
	if err := os.Mkdir(family, 0o700); err != nil {
		t.Fatal(err)
	}
	files, err := disk.OpenRecords(filepath.Join(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	fail := true
	calls := 0
	sync := func(_ context.Context, got string) (MirrorResult, error) {
		calls++
		if got != family {
			t.Fatalf("synced %s", got)
		}
		if fail {
			return MirrorResult{}, errors.New("認証できませんでした")
		}
		return MirrorResult{Revision: "abc"}, nil
	}
	k := &Keeper{Files: files, Name: "mirrors.json", Sync: sync}
	kept := []Kept{{Name: "family", Label: "家族", Dir: family, Every: KeepEvery}, {Name: "gone", Dir: filepath.Join(dir, "gone")}}
	start := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	for i, at := range []time.Duration{0, time.Minute, 30 * time.Minute, 60 * time.Minute} {
		k.Tick(ctx, start.Add(at), kept)
		s := k.Status()["family"]
		if want := []int{1, 1, 2, 3}[i]; s.Failures != want || (s.Failures < KeepAlertAfter) != s.Alerted.IsZero() {
			t.Fatalf("after %v: %+v", at, s)
		}
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want one each 30 minutes", calls)
	}
	if _, ok := k.Status()["gone"]; ok {
		t.Fatal("a copy whose directory is not there was attempted")
	}
	// A keeper started again reads the count; a success clears it.
	again := &Keeper{Files: files, Name: "mirrors.json", Sync: sync}
	if s := again.Status()["family"]; s.Failures != 3 || !s.Alerted.Equal(start.Add(time.Hour)) || !s.Since.Equal(start) {
		t.Fatalf("restarted: %+v", s)
	}
	fail = false
	again.Tick(ctx, start.Add(90*time.Minute), kept)
	if s := again.Status()["family"]; s.Failures != 0 || !s.Alerted.IsZero() || s.Revision != "abc" || s.Error != "" {
		t.Fatalf("after a success: %+v", s)
	}
	// A copy taken off the file is forgotten.
	again.Tick(ctx, start.Add(91*time.Minute), nil)
	if len(again.Status()) != 0 {
		t.Fatalf("status = %+v", again.Status())
	}
}
