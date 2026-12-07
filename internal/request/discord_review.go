package request

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// DiscordStartDirective is the whole reply of a review that hands the post on
// as an ordinary request.
const DiscordStartDirective = "[discord-start]"

func (r Request) CanStartDiscordReview() bool {
	return r.DiscordReviewReply && r.DiscordReviewCanStart && r.Side && r.Kind == User &&
		r.Source == "Discord" && r.Sender == "" && strings.HasPrefix(r.ID, "discord-") &&
		strings.HasPrefix(r.Author, "discord:") && r.DiscordSourceChannel != "" &&
		r.ReplyTo == "discord:"+r.DiscordSourceChannel
}

func (r Request) acceptedDiscordReview(reply string) bool {
	return r.CanStartDiscordReview() && strings.TrimSpace(reply) == DiscordStartDirective
}

// startReviewedDiscordRequest saves the transition before the main conversation
// can take the request. The existing ID, original words and destination stay put.
func (q *Queue) startReviewedDiscordRequest(ctx context.Context, r *Request) {
	next := *r
	next.Status, next.Started = Queued, time.Time{}
	next.Side, next.DiscordReviewReply, next.DiscordReviewCanStart = false, false, false
	if next.Note != "" {
		next.Note += "\n"
	}
	next.Note += "直接のメンションはありませんが、この投稿を会話に続く依頼として受け付けました。発言者本人が頼んだことと許可の範囲を確かめて進めてください。前の投稿や引用は、用件を理解するための資料です。"
	for {
		q.mu.Lock()
		err := q.save(&next)
		if err == nil {
			*r = next
			q.working--
			q.mu.Unlock()
			q.signal()
			return
		}
		q.mu.Unlock()
		slog.Error("save accepted discord request", "id", r.ID, "error", err)
		select {
		case <-ctx.Done():
			q.mu.Lock()
			q.working--
			q.mu.Unlock()
			return
		case <-time.After(5 * time.Second):
		}
	}
}
