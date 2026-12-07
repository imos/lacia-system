// Package deploying keeps marks that say a conversation is putting a new
// build onto a server. Other conversations look at them before they do the
// same, instead of asking each other who goes first.
//
// A mark lasts until its holder says it is done, or until it expires, so a
// conversation that forgets or stops does not hold the server for long.
package deploying

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
)

// DefaultFor is how long a mark lasts when the holder does not say.
const DefaultFor = 30 * time.Minute

// MaxFor bounds a mark.
const MaxFor = 2 * time.Hour

const file = "deploying.json"

type Mark struct {
	Target string    `json:"target"`
	Task   string    `json:"task"`
	By     string    `json:"by"`
	ByKey  string    `json:"by_key"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
}

// ErrHeld is returned when another conversation holds the target.
type ErrHeld struct{ Mark Mark }

func (e *ErrHeld) Error() string {
	return fmt.Sprintf("%sには、%sが%sで%sから反映しています（%sまで）。終わるのを待つか、%sと順番を相談してください",
		e.Mark.Target, e.Mark.By, e.Mark.Task, e.Mark.Since.Format("15:04"), e.Mark.Until.Format("15:04"), e.Mark.By)
}

type Store struct {
	dir *disk.Dir
	Now func() time.Time

	mu    sync.Mutex
	marks map[string]Mark
}

func Open(dir *disk.Dir) (*Store, error) {
	s := &Store{dir: dir, Now: time.Now, marks: map[string]Mark{}}
	data, err := dir.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var marks []Mark
	if err := json.Unmarshal(data, &marks); err != nil {
		return nil, err
	}
	for _, m := range marks {
		s.marks[m.Target] = m
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	return s.dir.WriteJSON(file, s.listLocked(time.Time{}))
}

func (s *Store) listLocked(now time.Time) []Mark {
	out := []Mark{}
	for _, m := range s.marks {
		if now.IsZero() || now.Before(m.Until) {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Target < out[j].Target })
	return out
}

// List returns the marks that have not expired.
func (s *Store) List() []Mark {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked(s.Now())
}

// ValidTarget checks the name of what is deployed to, a server named in
// the records' own procedures.
func ValidTarget(target string) error {
	if target == "" || len(target) > 80 || strings.ContainsAny(target, " \t\n/") {
		return errors.New("反映先は、空白やスラッシュのない名前で書いてください")
	}
	return nil
}

// Start marks the target for the conversation. The same conversation may
// start again to extend its mark; another one is refused with *ErrHeld
// until the mark is done or expires.
func (s *Store) Start(m Mark, span time.Duration) (Mark, error) {
	if err := ValidTarget(m.Target); err != nil {
		return Mark{}, err
	}
	if m.ByKey == "" || m.Task == "" {
		return Mark{}, errors.New("反映中の印は、タスクを指定して、CodexかClaude Codeの会話から付けてください")
	}
	if span <= 0 {
		span = DefaultFor
	}
	if span > MaxFor {
		span = MaxFor
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	if old, ok := s.marks[m.Target]; ok && now.Before(old.Until) {
		if old.ByKey != m.ByKey {
			return Mark{}, &ErrHeld{Mark: old}
		}
		m.Since = old.Since
	} else {
		m.Since = now
	}
	m.Until = now.Add(span)
	s.marks[m.Target] = m
	if err := s.saveLocked(); err != nil {
		return Mark{}, err
	}
	return m, nil
}

// Done removes the conversation's mark on the target. A mark of another
// conversation is left as it is, unless it has expired.
func (s *Store) Done(target, byKey string) (Mark, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.marks[target]
	if !ok {
		return Mark{}, false, nil
	}
	if old.ByKey != byKey && s.Now().Before(old.Until) {
		return Mark{}, false, &ErrHeld{Mark: old}
	}
	delete(s.marks, target)
	return old, true, s.saveLocked()
}
