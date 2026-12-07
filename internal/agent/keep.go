package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
)

// KeepAlertAfter is how many failures in a row are told about. One or two
// may be a passing fault of the network.
const KeepAlertAfter = 3

// KeepEvery is how often a copy is brought up to date when its settings
// do not say, and KeepEveryMin the shortest it may be.
const (
	KeepEvery    = 30 * time.Minute
	KeepEveryMin = 5 * time.Minute
)

// keepTimeout bounds one fetch; the first of a copy long behind is larger
// than the 25 seconds the records' own copy is given.
const keepTimeout = 2 * time.Minute

// Kept is a read-only copy of another lacia that is kept up to date: a
// mirror in the file of the machine.
type Kept struct {
	Name, Label, Dir string
	Every            time.Duration
}

// KeptState is what is remembered of a copy between attempts.
type KeptState struct {
	Attempted time.Time `json:"attempted,omitzero"`
	Synced    time.Time `json:"synced,omitzero"`
	Revision  string    `json:"revision,omitempty"`
	// Failures counts the failures in a row since Since. Alerted is when
	// they reached KeepAlertAfter, which names the one notice of the run.
	Failures int       `json:"failures,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Alerted  time.Time `json:"alerted,omitzero"`
	Error    string    `json:"error,omitempty"`
	// Backup is where the last update moved local changes that were in
	// its way.
	Backup string `json:"backup,omitempty"`
}

// Keeper brings the copies up to date with git fetch and a fast-forward
// (SyncMirror), and nothing more: it starts no conversation and calls no
// model, so a copy that keeps up costs nothing but the fetch. Only
// failures in a row are told about, by whoever shows Status.
type Keeper struct {
	// Files and Name are the file the states are kept in.
	Files *disk.Dir
	Name  string
	// Sync updates one copy; nil is SyncMirror.
	Sync func(ctx context.Context, dir string) (MirrorResult, error)

	mu      sync.Mutex
	states  map[string]*KeptState
	running atomic.Bool
}

// Tick updates each copy whose time has come, one after another, and
// keeps what happened. A copy whose directory is not there is passed
// over: the file of the machine may name it for another machine that
// shares the file. A Tick still running makes another return at once.
func (k *Keeper) Tick(ctx context.Context, now time.Time, kept []Kept) {
	if !k.running.CompareAndSwap(false, true) {
		return
	}
	defer k.running.Store(false)
	k.mu.Lock()
	k.load()
	names := map[string]bool{}
	var due []Kept
	for _, c := range kept {
		names[c.Name] = true
		if info, err := os.Stat(c.Dir); err != nil || !info.IsDir() {
			continue
		}
		every := max(c.Every, KeepEveryMin)
		if s := k.states[c.Name]; s == nil || now.Sub(s.Attempted) >= every || now.Before(s.Attempted) {
			due = append(due, c)
		}
	}
	changed := false
	for name := range k.states {
		if !names[name] {
			delete(k.states, name)
			changed = true
		}
	}
	k.mu.Unlock()
	for _, c := range due {
		if ctx.Err() != nil {
			break
		}
		k.attempt(ctx, now, c)
		changed = true
	}
	if changed {
		k.save()
	}
}

func (k *Keeper) attempt(ctx context.Context, now time.Time, c Kept) {
	update := k.Sync
	if update == nil {
		update = func(ctx context.Context, dir string) (MirrorResult, error) { return SyncMirror(ctx, dir, "") }
	}
	call, cancel := context.WithTimeout(ctx, keepTimeout)
	result, err := update(call, c.Dir)
	cancel()
	if err == nil && result.Backup != "" {
		k.mu.Lock()
		k.state(c.Name).Backup = result.Backup
		k.mu.Unlock()
		// The place of the changes is kept before the copy forgets it.
		if err = k.save(); err == nil {
			err = AcknowledgeMirrorRecovery(c.Dir, result.Backup)
		}
		slog.Info("mirror recovered", "name", c.Name, "backup", result.Backup, "local_only_files", len(result.LocalOnly))
	}
	if ctx.Err() != nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.state(c.Name)
	s.Attempted = now
	if err != nil {
		if s.Failures == 0 {
			s.Since = now
		}
		s.Failures++
		s.Error = err.Error()
		if s.Failures >= KeepAlertAfter && s.Alerted.IsZero() {
			s.Alerted = now
		}
		slog.Warn("mirror", "detail", "読むためだけのレイシアを最新にできませんでした。", "name", c.Name, "failures", s.Failures, "error", err)
		return
	}
	if s.Failures > 0 {
		slog.Info("mirror recovered from failures", "name", c.Name, "failures", s.Failures)
	}
	s.Synced, s.Revision = now, result.Revision
	s.Failures, s.Since, s.Alerted, s.Error = 0, time.Time{}, time.Time{}, ""
	slog.Info("mirror checked", "name", c.Name, "revision", result.Revision)
}

// Status is a copy of the states of the copies, by name.
func (k *Keeper) Status() map[string]KeptState {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.load()
	out := map[string]KeptState{}
	for name, s := range k.states {
		out[name] = *s
	}
	return out
}

// state is the state of name; k.mu is held.
func (k *Keeper) state(name string) *KeptState {
	if k.states[name] == nil {
		k.states[name] = &KeptState{}
	}
	return k.states[name]
}

// load reads the states once; k.mu is held. A file that cannot be read
// starts the counts over, which only delays a notice.
func (k *Keeper) load() {
	if k.states != nil {
		return
	}
	k.states = map[string]*KeptState{}
	data, err := k.Files.ReadFile(k.Name)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("mirror state", "detail", "読むためだけのレイシアの状態を読めませんでした。", "error", err)
		}
		return
	}
	if err := json.Unmarshal(data, &k.states); err != nil || k.states == nil {
		k.states = map[string]*KeptState{}
	}
}

func (k *Keeper) save() error {
	k.mu.Lock()
	data, _ := json.MarshalIndent(k.states, "", "  ")
	k.mu.Unlock()
	err := k.Files.WriteFile(k.Name, append(data, '\n'), 0o600)
	if err != nil {
		slog.Warn("mirror state", "detail", "読むためだけのレイシアの状態を保存できませんでした。", "error", err)
	}
	return err
}
