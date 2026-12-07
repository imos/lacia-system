package calendar

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/imos/lacia-system/internal/effect/disk"
)

// SnapshotState holds the served snapshot outside the record repository,
// in the file Name inside Dir. The server writes it from the calendars it
// reads itself.
type SnapshotState struct {
	Dir  *disk.Dir
	Name string
	mu   sync.Mutex
}

func (s *SnapshotState) Path() string { return filepath.Join(s.Dir.Path(), s.Name) }

// Publish stores a snapshot read by this server. The fetcher has already
// decided which sources can be replaced and which must be retained. A
// candidate that is invalid or not newer leaves the last snapshot in place.
func (s *SnapshotState) Publish(candidate []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot, err := validSnapshot(candidate)
	if err != nil {
		return fmt.Errorf("予定のスナップショットを検証できません: %w", err)
	}
	previous, err := s.Dir.ReadFile(s.Name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if old, err := validSnapshot(previous); err == nil && !snapshot.UpdatedAt.After(old.UpdatedAt) {
		return nil
	}
	return s.Dir.WriteFile(s.Name, candidate, 0o600)
}

func validSnapshot(data []byte) (Snapshot, error) {
	if len(data) > maxSnapshot {
		return Snapshot{}, errors.New("予定のスナップショットが大きすぎます")
	}
	snapshot, err := Parse(data)
	if err == nil && (!snapshot.Available || snapshot.UpdatedAt.IsZero()) {
		err = errors.New("予定の取得時刻がありません")
	}
	return snapshot, err
}
