package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/caller"
	"github.com/imos/lacia-system/internal/handover"
	"github.com/imos/lacia-system/internal/request"
	"github.com/imos/lacia-system/internal/task"
)

func TestTasklessAskFromConversationIsRefused(t *testing.T) {
	store, queue, h := chatServer(t)
	who := caller.Caller{Place: "local", Host: "mac", Agents: []caller.Agent{{Kind: caller.Codex, PID: 20, Thread: "trial"}}}
	const target = "/api/requests"
	before := len(store.List())
	code, reply := send(t, h, who, "POST", target, `{"id":"agent-ask","text":"記憶を直してください。","task":" "}`)
	if code != http.StatusBadRequest || !strings.Contains(reply, "--task") || len(store.List()) != before || queue.Pending() != 0 {
		t.Fatalf("taskless conversation: %d %s, tasks=%d queued=%d", code, reply, len(store.List()), queue.Pending())
	}
	code, reply = send(t, h, caller.Caller{}, "POST", target, `{"id":"person-ask","text":"記憶を直してください。"}`)
	var saved request.Request
	if err := json.Unmarshal([]byte(reply), &saved); err != nil || code != http.StatusCreated || !saved.ProvisionalTask ||
		!strings.Contains(request.Prompt(saved), "仮の題名で作りました") {
		t.Fatalf("direct command: %d %s, err=%v", code, reply, err)
	}
	code, _ = send(t, h, who, "POST", target, `{"id":"agent-ask","text":"記憶を直してください。","task":"T1001"}`)
	r, ok := queue.Get("agent-ask")
	if !ok || r.ProvisionalTask || r.Sender == "" || code != http.StatusCreated || queue.Pending() != 2 {
		t.Fatalf("conversation with task: %d %+v, queued=%d", code, r, queue.Pending())
	}
}

func TestTaskCloseoutAfterReply(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		child        bool
		change       string
		want         task.Status
	}{
		{name: "left-doing", answer: "依頼の作業を済ませました。", want: task.Review},
		{name: "classified-result", answer: "[lacia-result]\n依頼の作業を済ませました。", want: task.Review},
		{name: "classified-child-result", answer: "[lacia-start]\n担当に任せました。", child: true, want: task.Review},
		{name: "review-already-set", answer: "済みました。", change: "review", want: task.Review},
		{name: "working-owner", answer: "済みました。", change: "claim", want: task.Doing},
		{name: "pending-handover", answer: "済みました。", change: "handover", want: task.Doing},
		{name: "started-alone", answer: "[lacia-start]\n担当に任せました。", want: task.Doing},
		{name: "progress-alone", answer: "[lacia-progress]\n途中です。", want: task.Doing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testTaskCloseout(t, tc.answer, tc.child, tc.change, tc.want)
		})
	}
}

func testTaskCloseout(t *testing.T, answer string, child bool, change string, want task.Status) {
	t.Helper()
	store, s, _, _ := setupWaits(t)
	q, err := request.Open(testDir(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	s.Requests = q
	orig, _, err := q.Add(request.Request{ID: "ordinary-request", TaskID: "T1001", Text: "元の依頼をお願いします。"})
	if err != nil {
		t.Fatal(err)
	}
	last := orig.ID
	if child {
		last = "child-saved-result"
		_, _, err = q.Add(request.Request{ID: last, Kind: request.System, Source: "Codex", TaskID: orig.TaskID, ParentID: orig.ID, Text: "子が済みました。"})
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	q.Finished = func(r request.Request) {
		s.FinishTaskRequest(r)
		s.FinishTaskRequest(r)
		if r.ID == last {
			cancel()
		}
	}
	q.Work(ctx, false, func(ctx context.Context, prompt string) (string, string, error) {
		r := request.Current(ctx)
		if r.ID != orig.ID {
			return "[lacia-result]\n結果です。", "", nil
		}
		switch change {
		case "review":
			_, _, err = store.SetStatus(orig.TaskID, task.Review, "trial", "")
		case "claim":
			_, _, err = store.Claim(orig.TaskID, task.Owner{Label: "other", Session: "other"}, "trial", "")
		case "handover":
			_, _, err = s.Handovers.Add(handover.Handover{TaskID: orig.TaskID, Next: "local-codex", Then: "結果を確かめます。"})
		}
		if err != nil {
			t.Fatal(err)
		}
		return answer, "", nil
	}, nil)
	item, err := store.Get(orig.TaskID)
	if err != nil || item.Status != want || q.Pending() != 0 {
		t.Fatalf("closeout: status=%s (%v), queued=%d, want %s", item.Status, err, q.Pending(), want)
	}
	if want == task.Review && change == "" {
		history := taskEvents(store.Root(), item)
		last := history[len(history)-2].Event
		if !strings.Contains(item.Next(), "続ける作業があるか") || last.Request != orig.ID || last.Action != "unfinished_request_review" {
			t.Fatalf("missing reason: next=%q, event=%+v", item.Next(), last)
		}
	}
}
