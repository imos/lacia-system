package task

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A task the owner is to look at now is in the attention list already, so a
// date that has not come only tells the owner it is not yet (T1468).
func TestAwaitingUserKeepsNoLaterDate(t *testing.T) {
	s := newStore(t)
	item, err := s.Create(NewTask{Area: "work", Title: "あした確かめる", Status: Doing})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetField(item.ID, "review_at", "2099-12-08 09:00", ""); err != nil {
		t.Fatal(err)
	}
	for _, status := range []Status{Review, Closing} {
		_, changed, err := s.SetStatus(item.ID, status, "テスト", "")
		if !errors.Is(err, ErrAwaitsUserWithDate) || changed {
			t.Fatalf("%s with a later review_at: changed=%v err=%v", status, changed, err)
		}
		for _, want := range []string{"lacia task field " + item.ID + " review_atのように値を付けず", "lacia task set " + item.ID + " " + string(status), "lacia task set " + item.ID + " waiting"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal does not say %q:\n%v", want, err)
			}
		}
	}
	// Waiting until the date is what the date means.
	if got, _, err := s.SetStatus(item.ID, Waiting, "テスト", ""); err != nil || got.Status != Waiting {
		t.Fatalf("waiting with a later review_at: %+v %v", got, err)
	}
	if _, _, err := s.SetStatus(item.ID, Doing, "テスト", ""); err != nil {
		t.Fatal(err)
	}
	// A date that has come is consumed by the server and blocks nothing.
	if _, _, err := s.SetField(item.ID, "review_at", "2020-01-01 09:00", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetStatus(item.ID, Review, "テスト", ""); err != nil {
		t.Fatalf("review with a past review_at: %v", err)
	}
	if _, _, err := s.SetField(item.ID, "review_at", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"resume_on", "review_at"} {
		_, changed, err := s.SetField(item.ID, key, "2099-12-08 09:00", "")
		if !errors.Is(err, ErrAwaitsUserWithDate) || changed || !strings.Contains(err.Error(), "lacia task set "+item.ID+" doingのあと") {
			t.Fatalf("set a later %s on a task in review: changed=%v err=%v", key, changed, err)
		}
	}
	if _, _, err := s.SetField(item.ID, "review_at", "2020-01-02 09:00", ""); err != nil {
		t.Fatalf("a past review_at on a task in review: %v", err)
	}
}

func TestReviewWithLaterReviewAtIsShownAsAttention(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, JST)
	task := Task{ID: "T1001", Status: Review, ReviewAt: "2026-12-08 09:00"}
	if got := task.ReadyLabel(false).String(); got != "日時の指定（2026-12-08 09:00）が残っていますが、このタスクはもう要対応です" {
		t.Errorf("label: %q", got)
	}
	got := StateWarnings(task, nil, StateContext{Now: now})
	if len(got) != 1 || !strings.Contains(got[0].Message, "review_atが先の日時（2026-12-08 09:00）") {
		t.Errorf("warnings: %+v", got)
	}
	task.ReviewAt = "2026-12-07 09:00"
	if got := StateWarnings(task, nil, StateContext{Now: now}); len(got) != 0 {
		t.Errorf("a past review_at: %+v", got)
	}
	// Waiting tasks keep the date as the time they come back.
	task.Status, task.ReviewAt = Waiting, "2026-12-08 09:00"
	if got := task.ReadyLabel(false).String(); got != "2026-12-08 09:00以降要対応" {
		t.Errorf("waiting label: %q", got)
	}
}
