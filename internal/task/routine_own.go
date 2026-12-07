package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// A routine follows what its runs find in an ordinary task that names the
// routine in its front matter ("routine: S1008"). At most one such task is
// open per routine; it is the routine's own task, and later runs add to it
// instead of opening another. Nothing about the task is kept on the
// routine's side, so the two cannot drift apart.

// ErrRoutineTaskOpen is returned when a second open task would name the same
// routine.
var ErrRoutineTaskOpen = errors.New("この定期タスクには、閉じていないタスクがすでにあります")

func routineTaskOpen(routine, open string) error {
	return fmt.Errorf("%w。%sのいまのタスクは%sです。続きはそのタスクに書くか、そのタスクを閉じてから指定してください", ErrRoutineTaskOpen, routine, open)
}

// openRoutineTask is OpenRoutineTask for a caller that holds the lock.
// except names a task to leave out.
func (s *Store) openRoutineTask(routine, except string) (Task, bool) {
	for id, t := range s.tasks {
		if id != except && !t.Routine && t.RoutineOf == routine && !t.Status.Closed() {
			return *t, true
		}
	}
	return Task{}, false
}

// OpenRoutineTask returns the routine's own task, the open one that names it.
func (s *Store) OpenRoutineTask(routine string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.openRoutineTask(routine, "")
	if ok {
		return s.annotated(&t), true
	}
	return Task{}, false
}

// RoutineTasks lists the tasks a routine has had, newest first.
func (s *Store) RoutineTasks(routine string) []Task {
	var out []Task
	for _, t := range s.List() {
		if t.RoutineOf == routine {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return idLess(out[j].ID, out[i].ID) })
	return out
}

// RoutineCarry is what a closed own task of a routine had not settled: the
// items the server gathered and the unchecked items of its checklist. The
// next own task starts with them, so closing a task does not drop them.
type RoutineCarry struct {
	From    string
	Actions []RoutineAction
	Items   []string
}

// LastRoutineCarry reads what the most recently closed own task of routine
// left open. It is empty when an own task is open or none has closed.
func (s *Store) LastRoutineCarry(routine string) RoutineCarry {
	for _, t := range s.RoutineTasks(routine) {
		if !t.Status.Closed() {
			return RoutineCarry{}
		}
		carry := RoutineCarry{From: t.ID, Actions: t.RoutineActions()}
		for _, item := range checkItems(Section(withoutRoutineActionBlock(t.Body), "いまの状況")) {
			if !item.done {
				carry.Items = append(carry.Items, item.text)
			}
		}
		return carry
	}
	return RoutineCarry{}
}

// NewRoutineTask describes the own task a routine opens.
type NewRoutineTask struct {
	Routine string
	Area    string
	Title   string
	Why     string // the run that opened the task, for このタスクを作ったわけ
	Status  Status // Waiting when the server only collects; Todo when a run works in it
	Actor   string
	Carry   RoutineCarry
}

// StartRoutineTask opens the own task of a routine, carrying over what the
// last closed one left. When one is open already it is returned instead.
func (s *Store) StartRoutineTask(n NewRoutineTask) (Task, error) {
	if t, ok := s.OpenRoutineTask(n.Routine); ok {
		return t, nil
	}
	why := n.Why
	next := "次の実行で確かめます。" + OwnerName + "にお願いすることはありません。"
	var open string
	if n.Carry.From != "" && (len(n.Carry.Actions) > 0 || len(n.Carry.Items) > 0) {
		why += fmt.Sprintf("前のタスク（%s）が閉じたときに片づいていなかった項目を、このタスクへ写しました。次の回で確かめて、要らなければ外します。", n.Carry.From)
		for _, item := range n.Carry.Items {
			open += "- [ ] " + item + "\n"
		}
	}
	body := "## ひとことで\n\n定期タスク" + n.Routine + "の実行で見つかったことを追うタスクです。\n\n## このタスクを作ったわけ\n\n" + why + "\n\n## 次にすること\n\n" + next + "\n"
	if open != "" {
		body += "\n## いまの状況\n\n**" + openLabel + "**\n\n" + open
	}
	t, err := s.Create(NewTask{Area: n.Area, Title: n.Title, Status: n.Status, Body: body, Actor: n.Actor, Routine: n.Routine})
	if errors.Is(err, ErrRoutineTaskOpen) {
		if t, ok := s.OpenRoutineTask(n.Routine); ok {
			return t, nil
		}
	}
	if err != nil || len(n.Carry.Actions) == 0 {
		return t, err
	}
	at := time.Time{}
	for _, action := range n.Carry.Actions {
		if action.Last.After(at) {
			at = action.Last
		}
	}
	return s.MergeRoutineActions(t.ID, RoutineObservation{At: at, Check: true, Silent: true, Actions: n.Carry.Actions})
}

// RoutineTaskTitle is the title of an own task: the routine's title and the
// day of the run that opened it.
func RoutineTaskTitle(title string, at time.Time) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "定期タスク"
	}
	return title + "（" + at.Format(time.DateOnly) + "）"
}
