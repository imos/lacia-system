package deploying

import (
	"errors"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
)

func TestMarksAreHeldUntilDoneOrExpired(t *testing.T) {
	dir, err := disk.OpenTools(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Windows cannot remove a directory that is still open.
	t.Cleanup(func() { dir.Close() })
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	first, err := s.Start(Mark{Target: "example-main", Task: "T1", By: "a", ByKey: "ka"}, 0)
	if err != nil || !first.Until.Equal(now.Add(DefaultFor)) {
		t.Fatalf("start = %+v, %v", first, err)
	}
	var held *ErrHeld
	if _, err := s.Start(Mark{Target: "example-main", Task: "T2", By: "b", ByKey: "kb"}, 0); !errors.As(err, &held) || held.Mark.By != "a" {
		t.Fatalf("second = %v", err)
	}
	now = now.Add(10 * time.Minute)
	again, err := s.Start(Mark{Target: "example-main", Task: "T1", By: "a", ByKey: "ka"}, 3*time.Hour)
	if err != nil || !again.Since.Equal(first.Since) || !again.Until.Equal(now.Add(MaxFor)) {
		t.Fatalf("extend = %+v, %v", again, err)
	}
	reopened, err := Open(dir)
	if err != nil || len(reopened.marks) != 1 {
		t.Fatalf("reopened = %+v, %v", reopened, err)
	}
	if _, _, err := s.Done("example-main", "kb"); !errors.As(err, &held) {
		t.Fatalf("done by another = %v", err)
	}
	now = now.Add(MaxFor)
	if len(s.List()) != 0 {
		t.Fatal("an expired mark is listed")
	}
	if _, removed, err := s.Done("example-main", "kb"); err != nil || !removed {
		t.Fatalf("done after expiry = %v, %v", removed, err)
	}
	if err := ValidTarget("a b"); err == nil {
		t.Fatal("a target with a space")
	}
}
