package web

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/imos/lacia-system/internal/deploying"
	"github.com/imos/lacia-system/internal/task"
)

func (s *Server) apiDeploying(w http.ResponseWriter, _ *http.Request) {
	if s.Deploying == nil {
		writeJSON(w, http.StatusOK, []deploying.Mark{})
		return
	}
	writeJSON(w, http.StatusOK, s.Deploying.List())
}

// apiMarkDeploying starts or ends a conversation's mark on a server it puts
// a new build onto. Both are written in the task's history.
func (s *Server) apiMarkDeploying(w http.ResponseWriter, r *http.Request) {
	if s.Deploying == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "このサーバーでは、反映中の印を使えません"})
		return
	}
	var in struct {
		Action, Target, Task string
		Minutes              int
	}
	if !readJSON(w, r, 1<<16, &in) {
		return
	}
	sess, known := s.session(r)
	if !known {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "反映中の印は、CodexかClaude Codeの会話から付けてください"})
		return
	}
	var held *deploying.ErrHeld
	switch in.Action {
	case "start":
		t, err := s.Store.Get(in.Task)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "指定したタスクが見つかりません。タスクのIDを確かめてください"})
			return
		}
		m, err := s.Deploying.Start(deploying.Mark{Target: in.Target, Task: t.ID, By: sess.Label(), ByKey: sess.Key}, time.Duration(in.Minutes)*time.Minute)
		if errors.As(err, &held) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.Store.Log(t.ID, task.Event{Type: task.EventNote, By: sess.Label(), Text: fmt.Sprintf("%sへの反映を始めると記録しました（%sまで）。", m.Target, m.Until.Format("15:04"))})
		s.changed()
		writeJSON(w, http.StatusOK, m)
	case "done":
		m, removed, err := s.Deploying.Done(in.Target, sess.Key)
		if errors.As(err, &held) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if removed {
			s.Store.Log(m.Task, task.Event{Type: task.EventNote, By: sess.Label(), Text: fmt.Sprintf("%sへの反映が終わったので、反映中の印を外しました。", m.Target)})
			s.changed()
		}
		writeJSON(w, http.StatusOK, map[string]any{"mark": m, "removed": removed})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "actionには、startかdoneを指定してください"})
	}
}
