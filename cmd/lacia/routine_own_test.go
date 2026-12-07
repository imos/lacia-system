package main

import (
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/routine"
	"github.com/imos/lacia-system/internal/schedule"
	"github.com/imos/lacia-system/internal/task"
)

func TestRoutineSplitFollowsFindingsInOneOwnTask(t *testing.T) {
	a := newRoutineActionRuntime(t, true)
	a.testMode(t, "split")
	at := time.Date(2026, 12, 14, 0, 30, 0, 0, time.UTC)
	job := schedule.Job{ID: "S1013", Name: "S1013", Output: "matters"}
	if got := a.taskInstruction(job, a.tasks.Root(), true, at); got != "" {
		t.Fatalf("no own task yet: %q", got)
	}
	if got := a.instruction(job); !strings.Contains(got, "用件が出た回にサーバーが作ります") {
		t.Fatalf("instruction before any task: %s", got)
	}
	quiet := schedule.Run{ID: "quiet", At: at, Outcome: schedule.RunNothing}
	if err := a.observe("S1013", quiet); err != nil {
		t.Fatal(err)
	}
	if len(a.tasks.List()) != 0 {
		t.Fatalf("a quiet run opened a task: %+v", a.tasks.List())
	}
	matter := routine.Matter{Key: "review/1", Revision: "1", Summary: "レビューをお願いします。"}
	first := schedule.Run{ID: "first", At: at.Add(time.Hour), Outcome: schedule.RunDone, Matters: []routine.Matter{matter}}
	if err := a.observe("S1013", first); err != nil {
		t.Fatal(err)
	}
	own, ok := a.tasks.OpenRoutineTask("S1013")
	if !ok || own.Status != task.Review || own.RoutineOf != "S1013" || own.Title != "定期タスクです（2026-12-14）" ||
		!strings.Contains(task.Section(own.Body, "このタスクを作ったわけ"), "12月14日10:30の回") {
		t.Fatalf("own task: %+v", own)
	}
	second := schedule.Run{ID: "second", At: at.Add(2 * time.Hour), Outcome: schedule.RunDone,
		Matters: []routine.Matter{matter, {Key: "review/2", Revision: "1", Summary: "もう1件お願いします。"}}}
	if err := a.observe("S1013", second); err != nil {
		t.Fatal(err)
	}
	if list := a.tasks.RoutineTasks("S1013"); len(list) != 1 || len(list[0].RoutineActions()) != 2 {
		t.Fatalf("a later run must add to the same task: %+v", list)
	}
	for _, want := range []string{"タスク" + own.ID + "があります", "lacia task show " + own.ID} {
		if got := a.taskInstruction(job, a.tasks.Root(), true, at); !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if got := a.instruction(job); !strings.Contains(got, "いま"+own.ID+"です") {
		t.Errorf("instruction: %s", got)
	}
}

func TestRoutineSplitGivesAWorkingRoutineItsTaskBeforeTheRun(t *testing.T) {
	a := newRoutineActionRuntime(t, true)
	a.testMode(t, "split")
	at := time.Date(2026, 12, 14, 0, 30, 0, 0, time.UTC)
	weekly := schedule.Job{ID: "S1014", Name: "S1014", Output: "task"}
	got := a.taskInstruction(weekly, a.tasks.Root(), false, at)
	own, ok := a.tasks.OpenRoutineTask("S1014")
	if !ok || !strings.Contains(got, "この定期タスクのタスク"+own.ID+"で進めてください") || !strings.Contains(got, "新しいタスクは作りません") {
		t.Fatalf("instruction %q, task %+v", got, own)
	}
	if again := a.taskInstruction(weekly, a.tasks.Root(), false, at.Add(7*24*time.Hour)); !strings.Contains(again, own.ID) || len(a.tasks.List()) != 1 {
		t.Fatalf("the next run must continue %s: %q", own.ID, again)
	}
	// A run that names its own task as a handoff adds nothing to follow.
	run := schedule.Run{ID: "weekly", At: at, Outcome: schedule.RunDone, Handoffs: []routine.Handoff{{Matter: routine.Matter{Key: "week", Revision: "1"}, TaskID: own.ID}}}
	if err := a.observe("S1014", run); err != nil {
		t.Fatal(err)
	}
	if current, _ := a.tasks.Get(own.ID); len(current.RoutineActions()) != 0 {
		t.Fatalf("self handoff became an item: %+v", current.RoutineActions())
	}
}

func TestRoutineTasksModeKeepsTheRoutineTask(t *testing.T) {
	a := newRoutineActionRuntime(t, true)
	a.testMode(t, "tasks")
	run := schedule.Run{ID: "first", At: time.Now(), Outcome: schedule.RunDone, Matters: []routine.Matter{{Key: "x", Revision: "1", Summary: "お願いします。"}}}
	if err := a.observe("S1013", run); err != nil {
		t.Fatal(err)
	}
	if got, err := a.tasks.Get("S1013"); err != nil || !got.Routine {
		t.Fatalf("tasks mode: %+v %v", got, err)
	}
	if _, ok := a.tasks.OpenRoutineTask("S1013"); ok {
		t.Fatal("tasks mode opened an own task")
	}
}
