package web

import (
	"github.com/imos/lacia-system/internal/handover"
)

// storeHandover adds a message after writing down what its receiver needs
// to read it at a glance: the title of the task, and who the sender is.
func (s *Server) storeHandover(h handover.Handover) (handover.Handover, bool, error) {
	s.describeHandover(&h)
	return s.Handovers.Add(h)
}

// describeHandover fills in the task title and the sender. The sender is
// told by roles that hold wherever the server and the conversations run:
// the server itself, the conversation that keeps the task or works on it,
// a subagent, or the conversation that registered a wait. Names of places
// and profiles stay in the sender's label, which the receiver already sees.
func (s *Server) describeHandover(h *handover.Handover) {
	t, err := s.Store.Get(h.TaskID)
	if err == nil && h.TaskTitle == "" {
		h.TaskTitle = t.Title
	}
	if h.Sender != "" {
		return
	}
	switch {
	case h.FromKey == "" && h.From == "レイシア":
		h.Sender = handover.SenderServer
	case h.FromKey == "":
		// A request from a paired profile (lacia handoff) names that
		// profile in From.
		if h.From != "" && h.From != "コマンド" {
			h.Sender = "相手のプロファイルから"
		}
	case h.WaitID != "":
		h.Sender = "終了待ち" + h.WaitID + "を登録した会話"
	case h.Conversation != "" && h.FromKey == h.Conversation:
		h.Sender = "この会話自身か、この会話から起動したサブエージェント"
	case err == nil && t.KeeperSession == h.FromKey:
		h.Sender = "このタスクの受け持ちの会話"
	case err == nil && t.OwnerSession == h.FromKey:
		h.Sender = "このタスクの担当の会話"
	default:
		h.Sender = "別の会話"
		if s.Sessions != nil {
			if sess, ok := s.Sessions.Get(h.FromKey); ok && sess.Subagent {
				h.Sender = "別の会話のサブエージェント"
			}
		}
	}
}
