package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imos/lacia-system/internal/deploying"
	"github.com/imos/lacia-system/internal/handover"
	"github.com/imos/lacia-system/internal/task"
)

func TestTheConversationThatWorkedOnATaskIsToldWhenAnotherTakesItUp(t *testing.T) {
	store, s, h, _ := setupWaits(t)
	setDestinationTestServer(s)
	s.Sessions.Now = s.Now
	as(t, h, macClaude, "POST", "/api/tasks/T1001", `{"status":"doing"}`)
	if _, _, err := store.SetStatus("T1001", task.Review, "local-claude", ""); err != nil {
		t.Fatal(err)
	}
	as(t, h, macCodex, "POST", "/api/tasks/T1001", `{"status":"doing"}`)
	notices := s.Handovers.List(func(h handover.Handover) bool { return h.TaskID == "T1001" && h.IsNotice() })
	if len(notices) != 1 {
		t.Fatalf("notices = %+v", notices)
	}
	n := notices[0]
	if n.ConversationLabel != "local-claude" || !n.Held || !strings.Contains(n.Then, "この会話（local-claude）からlocal-codexに替わりました") {
		t.Fatalf("notice = %+v", n)
	}
	if log := logOf(t, store, "T1001"); !strings.Contains(log, "前の担当のlocal-claudeへ") {
		t.Errorf("log = %s", log)
	}
	if !n.OwnerChange || n.Sender != handover.SenderServer || !strings.Contains(n.DoText(), "local-codexと調整してください") || !strings.Contains(n.Then, "`lacia task set T1001 doing`で引き受けました") {
		t.Fatalf("owner change notice = %+v", n)
	}
	// The previous owner has ended: the notice goes to nobody else, the
	// new owner above all.
	s.redeliver(n, s.Now(), handover.TryEnded)
	if got, _ := s.Handovers.Get(n.ID); got.State != handover.Skipped || got.Conversation != n.Conversation {
		t.Fatalf("after the previous owner ended = %+v", got)
	}
	// The same conversation starting again tells nobody.
	as(t, h, macCodex, "POST", "/api/tasks/T1001", `{"status":"doing"}`)
	if got := len(s.Handovers.List(func(h handover.Handover) bool { return h.IsNotice() })); got != 1 {
		t.Fatalf("notices after the same owner = %d", got)
	}
}

func TestANoticeAboutAnotherTaskIsWrittenInBoth(t *testing.T) {
	store, s, h, _ := setupWaits(t)
	setDestinationTestServer(s)
	if code := status(h, macCodex, "/api/handovers", `{"task":"T1001","next":"local-claude","kind":"handover","then":"x","about":"T1002"}`); code != http.StatusBadRequest {
		t.Fatalf("about on a handover = %d", code)
	}
	out := as(t, h, macCodex, "POST", "/api/handovers", `{"task":"T1001","next":"local-claude","kind":"notice","then":"反映の順番です。","about":"T1002"}`)
	item := out["handover"].(map[string]any)
	if item["about"] != "T1002" {
		t.Fatalf("handover = %v", item)
	}
	if log := logOf(t, store, "T1002"); !strings.Contains(log, "このタスクの用件で") || !strings.Contains(log, "反映の順番です。") {
		t.Errorf("T1002 log = %s", log)
	}
	if log := logOf(t, store, "T1001"); !strings.Contains(log, "用件はタスクT1002です。") {
		t.Errorf("T1001 log = %s", log)
	}
	_, body, _ := get(t, h, "/api/handovers?task=T1002")
	if !strings.Contains(body, item["id"].(string)) {
		t.Errorf("not listed under T1002: %s", body)
	}
	got, _ := s.Handovers.Get(item["id"].(string))
	if text := handover.QueueMessage(got, "オーナーさん", false); !strings.Contains(text, "用件はタスクT1002") || !strings.Contains(text, "方針を変える内容") ||
		!strings.HasPrefix(text, "local-codex（別の会話）から連絡（タスクT1001「") {
		t.Errorf("queue message = %s", text)
	}
}

func TestOnlyOneConversationMarksAServerItDeploysTo(t *testing.T) {
	store, s, h, now := setupWaits(t)
	setDestinationTestServer(s)
	marks, err := deploying.Open(testDir(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	marks.Now = func() time.Time { return *now }
	s.Deploying = marks
	as(t, h, macClaude, "POST", "/api/deploying", `{"action":"start","target":"example-main","task":"T1001"}`)
	if code := status(h, macCodex, "/api/deploying", `{"action":"start","target":"example-main","task":"T1002"}`); code != http.StatusConflict {
		t.Fatalf("a second mark = %d", code)
	}
	if code := status(h, macCodex, "/api/deploying", `{"action":"done","target":"example-main"}`); code != http.StatusConflict {
		t.Fatalf("taking off another's mark = %d", code)
	}
	_, body, _ := get(t, h, "/api/deploying")
	if !strings.Contains(body, "example-main") {
		t.Fatalf("list = %s", body)
	}
	as(t, h, macClaude, "POST", "/api/deploying", `{"action":"done","target":"example-main"}`)
	as(t, h, macCodex, "POST", "/api/deploying", `{"action":"start","target":"example-main","task":"T1002","minutes":10}`)
	*now = now.Add(11 * time.Minute)
	as(t, h, macClaude, "POST", "/api/deploying", `{"action":"start","target":"example-main","task":"T1001"}`)
	if log := logOf(t, store, "T1001"); !strings.Contains(log, "example-mainへの反映を始めると記録しました") || !strings.Contains(log, "反映中の印を外しました") {
		t.Errorf("log = %s", log)
	}
}
