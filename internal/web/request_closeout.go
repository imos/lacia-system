package web

import (
	"log/slog"

	"github.com/imos/lacia-system/internal/request"
)

// FinishTaskRequest puts a task back on the attention list when the whole
// reply to a request about it has gone out and the task is still in progress
// with nobody on it and no condition to continue.
func (s *Server) FinishTaskRequest(r request.Request) {
	if s.Requests == nil || !s.Store.KeepsTasks() {
		return
	}
	s.acceptMu.Lock()
	defer s.acceptMu.Unlock()
	original, ok := s.Requests.CompletedTaskRequest(r)
	if !ok || !s.shouldReviewTaskRequest(original) {
		return
	}
	changed, err := s.Store.ReviewUnfinishedRequest(original.TaskID, original.ID)
	if err != nil {
		slog.Warn("task closeout review failed", "task", original.TaskID, "request", original.ID, "error", err)
		return
	}
	if changed {
		s.changed()
	}
}

func (s *Server) shouldReviewTaskRequest(original request.Request) bool {
	item, err := s.Store.Get(original.TaskID)
	if err != nil || item.Routine || !s.taskListContext().requestFinished(item) || !s.Requests.LatestTaskRequest(original) {
		return false
	}
	if s.ScheduleDispatch != nil {
		for _, e := range s.ScheduleDispatch.List("") {
			if e.Request != "" && !e.Result.Settled && e.Request == original.ID {
				return false
			}
		}
	}
	return true
}
