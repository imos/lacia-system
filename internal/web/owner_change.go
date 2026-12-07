package web

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/imos/lacia-system/internal/caller"
	"github.com/imos/lacia-system/internal/handover"
	"github.com/imos/lacia-system/internal/task"
)

// tellPreviousOwner lets the conversation that worked on a task last know
// that another one has taken it up, so that it does not go on writing in
// the task with what it knew before. Only a conversation that is still
// running on a registered device is told; the notice stays with it.
func (s *Server) tellPreviousOwner(t task.Task, previous task.Owner, now caller.Session, claim bool, note string) {
	if s.Handovers == nil || s.Sessions == nil || previous.Session == "" || previous.Session == now.Key {
		return
	}
	sess, ok := s.Sessions.Get(previous.Session)
	if !ok || sess.Subagent || !sess.Caller.Known() || s.Now().Sub(sess.Last) >= caller.Active || !s.reachesRunning(sess) {
		return
	}
	next, err := s.resolveHandover(sess.Caller.Name())
	if err != nil {
		return
	}
	how := "`lacia task set " + t.ID + " doing`"
	if claim {
		how = "`lacia task claim " + t.ID + "`"
	}
	text := fmt.Sprintf("タスク%sの担当が、この会話（%s）から%sに替わりました。%sが%sで引き受けました。", t.ID, previous.Label, now.Label(), now.Label(), how)
	if note = strings.TrimSpace(note); note != "" {
		text += "引き受けたときに添えられたことば：" + summary(note, 200)
	}
	do := fmt.Sprintf("タスク%sの本文や履歴に書く前に、`lacia tell --notice --task %s`で%sと調整してください。書く予定がなければ、することはありません。", t.ID, t.ID, now.Label())
	item, added, err := s.storeHandover(handover.Handover{
		TaskID: t.ID, Kind: handover.KindNotice, Next: next, From: "レイシア", Sender: handover.SenderServer, Do: do, OwnerChange: true,
		Conversation: sess.Key, ConversationLabel: sess.Label(), Held: true, Then: text,
	})
	if err != nil {
		slog.Warn("tell previous owner", "task", t.ID, "error", err)
		return
	}
	if added {
		s.Store.Log(t.ID, task.Event{Type: task.EventHandover, Handover: item.ID,
			Text: fmt.Sprintf("前の担当の%sへ、担当が%sに替わったことを知らせます（連絡%s）。", sess.Label(), now.Label(), item.ID)})
		s.changed()
	}
}
