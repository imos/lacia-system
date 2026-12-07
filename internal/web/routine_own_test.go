package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/task"
)

func TestRoutineOwnTaskIsShownWithItsRoutine(t *testing.T) {
	s, h := setupRoutine(t)
	own, err := s.Store.StartRoutineTask(task.NewRoutineTask{Routine: "S1001", Area: "work", Title: task.RoutineTaskTitle("GitHubの確認", time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)),
		Why: "12月14日09:00の回で見つかったことを追うために作りました。", Status: task.Waiting, Actor: "テスト"})
	if err != nil {
		t.Fatal(err)
	}
	code, page, _ := get(t, h, "/routines/S1001")
	if code != http.StatusOK || !strings.Contains(page, "この定期タスクのタスク") || !strings.Contains(page, own.ID+" GitHubの確認（2026-12-14）") || !strings.Contains(page, "いまのタスク") {
		t.Fatalf("routine page %d: %s", code, page)
	}
	code, page, _ = get(t, h, "/tasks/"+own.ID)
	if code != http.StatusOK || !strings.Contains(page, "定期タスクS1001（GitHubの確認）</a>から") {
		t.Fatalf("task page %d: %s", code, page)
	}
}
