package web

import (
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"

	"github.com/imos/lacia-system/internal/caller"
	"github.com/imos/lacia-system/internal/handover"
	"github.com/imos/lacia-system/internal/self"
	"github.com/imos/lacia-system/internal/task"
)

const deliveryFailed = "delivery_failed"

func (s *Server) handoverTargetsSubagent(item handover.Handover) bool {
	if s.Sessions == nil || item.Conversation == "" {
		return false
	}
	sess, ok := s.Sessions.Get(item.Conversation)
	return ok && sess.Subagent
}

func (s *Server) failSubagentHandover(id, attempt string, now time.Time, exitCode int) (handover.Handover, error) {
	item, changed, err := s.Handovers.Update(id, func(item *handover.Handover) bool {
		to, err := caller.ParseDestination(item.Next)
		if err != nil || to.Kind != caller.Codex || item.Attempt != attempt || item.Closed() || !item.DeliveredAt.IsZero() || item.Via != "" {
			return false
		}
		if exitCode != 0 && (attempt == "" || item.Started.IsZero() || !item.Ended.IsZero() || item.Runnable()) {
			return false
		}
		item.State, item.Ended, item.ExitCode = handover.Failed, now, exitCode
		return true
	})
	if err != nil {
		return item, err
	}
	if changed {
		s.changed()
	}
	if item.Attempt == attempt && item.State == handover.Failed && !item.FailureHandled {
		err = s.completeHandoverFailure(item)
	}
	return item, err
}

func (s *Server) processHandoverFailure(item handover.Handover, now time.Time) bool {
	if item.State == handover.Failed {
		if !item.FailureHandled {
			if err := s.completeHandoverFailure(item); err != nil {
				slog.Warn("complete handover failure", "id", item.ID, "error", err)
			}
		}
		return true
	}
	if item.Runnable() && s.handoverTargetsSubagent(item) {
		if _, err := s.failSubagentHandover(item.ID, item.Attempt, now, 0); err != nil {
			slog.Warn("reject subagent handover", "id", item.ID, "error", err)
		}
		return true
	}
	if item.OneWay() {
		if !item.Closed() && (item.Stale(now) || !item.Started.IsZero() && now.Sub(item.Started) >= handover.AckWithin) {
			s.skipHandover(item, now, "送り手へのお知らせが届いたか確かめられませんでした。")
		}
		return true
	}
	return false
}

func (s *Server) completeHandoverFailure(item handover.Handover) error {
	why := fmt.Sprintf("タスク%sの%sを%sへ%s", item.TaskID, subject(item), item.DestinationLabel(), item.StatusText())
	if err := s.recordHandoverIssue(item, deliveryFailed, why); err != nil {
		return err
	}
	if !item.OneWay() {
		if err := s.queueHandoverFailureNotice(item, why); err != nil {
			return err
		}
	}
	_, changed, err := s.Handovers.Update(item.ID, func(h *handover.Handover) bool {
		h.FailureHandled = true
		return true
	})
	if changed {
		s.changed()
	}
	return err
}

func (s *Server) queueHandoverFailureNotice(item handover.Handover, why string) error {
	_, err := s.queueSenderNotice(item, false, why)
	return err
}

// queueSenderNotice tells the sender of item, when its conversation is
// still running, that item could not be delivered or, with unread, that
// it has not been read yet. It does nothing for a sender that has ended.
func (s *Server) queueSenderNotice(item handover.Handover, unread bool, why string) (bool, error) {
	t, err := s.Store.Get(item.TaskID)
	if err != nil || t.Status.Closed() || item.FromKey == "" || s.Sessions == nil {
		return false, nil
	}
	sender, ok := s.Sessions.Get(item.FromKey)
	if !ok || sender.Subagent || !sender.Caller.Known() || s.Now().Sub(sender.Last) >= caller.Active || !s.reachesRunning(sender) {
		return false, nil
	}
	next, err := s.resolveHandover(sender.Caller.Name())
	if err != nil {
		return false, nil
	}
	// The state and history can be recovered independently of the outbox save.
	// A stable ID ensures a retry preserves the same delivery reservation.
	salt, heading := "handover failure ", handover.FailureNoticeHeading
	if unread {
		salt, heading = "notice unread ", handover.UnreadNoticeHeading
	}
	sum := sha256.Sum256([]byte(salt + item.ID))
	_, _, err = s.storeHandover(handover.Handover{
		ID: fmt.Sprintf("H%x", sum[:12]), TaskID: item.TaskID, Kind: handover.KindNotice,
		Next: next, From: "レイシア", Conversation: sender.Key, ConversationLabel: sender.Label(),
		FailureFor: item.ID, Unread: unread,
		Then: heading + fmt.Sprintf("%s受け取りの記録は不要です。詳しい状態は `lacia wait show %s` で確かめられます。", why, item.ID),
	})
	return err == nil, err
}

// tellUnreadNotice tells the sender once that a notice has not been read
// in handover.UnreadAfter. The notice itself stays with its conversation.
func (s *Server) tellUnreadNotice(item handover.Handover, now time.Time) {
	_, changed, err := s.Handovers.Update(item.ID, func(h *handover.Handover) bool {
		if !h.UnreadLong(now) {
			return false
		}
		h.UnreadTold = now
		return true
	})
	if err != nil || !changed {
		if err != nil {
			slog.Warn("record unread notice", "id", item.ID, "error", err)
		}
		return
	}
	why := fmt.Sprintf("タスク%sの%sは、%sへ届けてから10分たちましたが、まだ受け取りの記録がありません。宛先が読むまで残しています。急ぐときは、lacia whoで宛先の様子を確かめ、タスクの担当と相談してください。", item.TaskID, subject(item), item.DestinationLabel())
	queued, err := s.queueSenderNotice(item, true, why)
	if err != nil {
		slog.Warn("tell sender of unread notice", "id", item.ID, "error", err)
	}
	text := fmt.Sprintf("%sは、%sへ届けてから10分たっても読まれていません。", subject(item), item.DestinationLabel())
	if queued {
		text += "送り手の" + item.From + "に知らせます。"
	}
	s.Store.Log(item.TaskID, task.Event{Type: task.EventHandover, Handover: item.ID, Text: text})
	s.changed()
}

// noteFriction writes down, for the nightly rewrite, a place where the
// conversations did not reach each other. The rewrite turns notes that
// keep coming back into candidates of things to fix in the system.
func (s *Server) noteFriction(taskID, text string) {
	if s.Self == nil {
		return
	}
	if _, err := s.Self.AddNote(self.Note{Task: taskID, Text: "会話どうしの連絡で、" + text + "（サーバーが書き留めました。仕組みで直せそうなことの材料です。）"}); err != nil {
		slog.Warn("note friction", "task", taskID, "error", err)
	}
}
