package task

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func startOwn(t *testing.T, s *Store, carry RoutineCarry) Task {
	t.Helper()
	got, err := s.StartRoutineTask(NewRoutineTask{
		Routine: "S1011", Area: "work", Title: RoutineTaskTitle("認証を確かめる", time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)),
		Why: "12月14日09:00の回で見つかったことを追うために、サーバーが作りました。", Status: Waiting, Actor: "テスト", Carry: carry,
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRoutineOwnTaskIsTheOnlyOpenOne(t *testing.T) {
	s := newRoutineStore(t)
	first := startOwn(t, s, RoutineCarry{})
	if first.RoutineOf != "S1011" || first.Status != Waiting || first.Title != "認証を確かめる（2026-12-14）" ||
		!strings.Contains(Section(first.Body, "このタスクを作ったわけ"), "12月14日09:00の回") {
		t.Fatalf("own task: %+v", first)
	}
	if again := startOwn(t, s, RoutineCarry{}); again.ID != first.ID {
		t.Fatalf("a second start opened %s besides %s", again.ID, first.ID)
	}
	if _, err := s.Create(NewTask{Area: "work", Title: "別のタスク", Routine: "S1011"}); !errors.Is(err, ErrRoutineTaskOpen) || !strings.Contains(err.Error(), first.ID) {
		t.Fatalf("a second open own task: %v", err)
	}
	other, err := s.Create(NewTask{Area: "work", Title: "ほかのタスク"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetField(other.ID, "routine", "S1011", "テスト"); !errors.Is(err, ErrRoutineTaskOpen) {
		t.Fatalf("naming the routine on another open task: %v", err)
	}
	if open, ok := s.OpenRoutineTask("S1011"); !ok || open.ID != first.ID {
		t.Fatalf("open own task: %+v %v", open, ok)
	}
	// With no task.md of its own, the routine's ID reaches the open task.
	if got, err := s.Get("S1011"); err != nil || got.ID != first.ID {
		t.Fatalf("routine ID: %+v %v", got, err)
	}
	// The routine is the condition of the wait; it cannot be taken away.
	if _, _, err := s.SetField(first.ID, "routine", "", "テスト"); !errors.Is(err, ErrWaitingNeedsCondition) {
		t.Fatalf("removing the last condition: %v", err)
	}
	if _, _, err := s.SetStatus(first.ID, Done, "テスト", ""); err != nil {
		t.Fatal(err)
	}
	second := startOwn(t, s, RoutineCarry{})
	if second.ID == first.ID {
		t.Fatal("a closed own task was reused")
	}
	if _, _, err := s.SetStatus(first.ID, Review, "テスト", ""); !errors.Is(err, ErrRoutineTaskOpen) {
		t.Fatalf("reopening while another is open: %v", err)
	}
	if list := s.RoutineTasks("S1011"); len(list) != 2 || list[0].ID != second.ID {
		t.Fatalf("routine tasks: %+v", list)
	}
}

func TestRoutineOwnTaskClosesWhenSettledAndCarriesWhatIsLeft(t *testing.T) {
	s := newRoutineStore(t)
	own := startOwn(t, s, RoutineCarry{})
	at := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	owner := RoutineAction{Key: "matter:pr", Revision: "1", Text: "PR #63のレビューを、どなたに頼むか決めていただきます。", Owner: true}
	scope := RoutineAction{Key: "run:scope:read", Scope: "read", Revision: "x", Text: "読めなかった範囲を、もう1度確かめます。", Technical: true}
	got, err := s.MergeRoutineActions(own.ID, RoutineObservation{At: at, Actions: []RoutineAction{owner, scope}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != Review || len(got.RoutineActions()) != 2 {
		t.Fatalf("after the run: %+v", got)
	}
	// The owner closes it with the decision still open.
	if _, _, err := s.SetStatus(own.ID, Done, "テスト", ""); err != nil {
		t.Fatal(err)
	}
	carry := s.LastRoutineCarry("S1011")
	if carry.From != own.ID || len(carry.Actions) != 2 {
		t.Fatalf("carry: %+v", carry)
	}
	carry.Items = []string{"PR #63の取り込みを見届ける"}
	next := startOwn(t, s, carry)
	if next.Status != Review || len(next.RoutineActions()) != 2 ||
		!strings.Contains(next.Body, "- [ ] PR #63の取り込みを見届ける") || !strings.Contains(next.Body, own.ID) {
		t.Fatalf("carried task: %s %+v", next.Status, next.Body)
	}
	if _, _, err := s.CheckItem(next.ID, "PR #63", "テスト"); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for _, item := range next.RoutineActions() {
		if item.Owner {
			tokens = append(tokens, item.resolutionToken())
		}
	}
	got, _, err = s.ResolveRoutineMatters("S1011", tokens, "テスト")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != next.ID || got.Status != Waiting {
		t.Fatalf("after the decision: %+v", got)
	}
	// The next run reads the range again: nothing is left, and the task closes.
	got, err = s.MergeRoutineActions(next.ID, RoutineObservation{At: at.Add(24 * time.Hour), Verified: []string{"read"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != Done {
		t.Fatalf("a settled own task stays open: %+v", got)
	}
	if carry := s.LastRoutineCarry("S1011"); len(carry.Actions)+len(carry.Items) != 0 {
		t.Fatalf("a settled task carries: %+v", carry)
	}
}

func TestRoutineOwnTaskKeepsAnOpenChecklist(t *testing.T) {
	s := newRoutineStore(t)
	own := startOwn(t, s, RoutineCarry{From: "T0001", Items: []string{"前の週の残りを確かめる"}})
	at := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	scope := RoutineAction{Key: "run:scope:read", Scope: "read", Revision: "x", Text: "もう1度確かめます。", Technical: true}
	if _, err := s.MergeRoutineActions(own.ID, RoutineObservation{At: at, Actions: []RoutineAction{scope}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.MergeRoutineActions(own.ID, RoutineObservation{At: at.Add(time.Hour), Verified: []string{"read"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != Waiting {
		t.Fatalf("an unchecked item must keep the task open: %+v", got)
	}
}
