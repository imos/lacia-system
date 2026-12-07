package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/request"
	"github.com/imos/lacia-system/internal/task"
	"github.com/imos/lacia-system/internal/testrecords"
	"github.com/imos/lacia-system/internal/web"
)

// peerServers are two profiles that know each other, each behind its own
// HTTP server in this process: work keeps the tasks and passes messages on,
// and home answers people on the chat and hands work back. They talk over
// loopback only; nothing reaches Discord or another machine. Use it to try
// what crosses profiles before it is deployed, instead of waiting for the
// real thing to happen.
type peerServers struct {
	work, home           *web.Server
	workURL, homeURL     string
	workStore, homeStore *task.Store
	// workQueue has what the work side's conversations are asked, homeQueue
	// what the home side's are, and sent what work passed on to home.
	workQueue, homeQueue, sent *request.Queue
}

// startPeers starts both servers, with the labels of the real settings. The
// lacia command talks to neither until onWork or onHome is called.
func startPeers(t *testing.T) *peerServers {
	t.Helper()
	open := func(areas string) *task.Store {
		root := t.TempDir()
		os.MkdirAll(filepath.Join(root, ".lacia"), 0o755)
		os.WriteFile(filepath.Join(root, task.ConfigFile), []byte(`{"areas":[`+areas+`]}`), 0o644)
		store, err := task.Open(testrecords.Init(t, root))
		if err != nil {
			t.Fatal(err)
		}
		testrecords.CloseLater(t, store)
		return store
	}
	queue := func() *request.Queue {
		q, err := request.Open(testDir(t, t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	// Each server needs the other's address before it is built, so both
	// listen first and get their handlers after.
	var workHandler, homeHandler http.Handler
	workTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { workHandler.ServeHTTP(w, r) }))
	t.Cleanup(workTS.Close)
	homeTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { homeHandler.ServeHTTP(w, r) }))
	t.Cleanup(homeTS.Close)

	p := &peerServers{workURL: workTS.URL, homeURL: homeTS.URL, workStore: open(`"work","family"`), homeStore: open(`"family"`),
		workQueue: queue(), homeQueue: queue(), sent: queue()}
	p.work = &web.Server{Store: p.workStore, Requests: p.workQueue, Peer: &web.Peer{URL: p.homeURL, Sent: p.sent},
		Label: "仕事モード", PeerLabel: "家庭モード", People: "ご家族"}
	p.home = &web.Server{Store: p.homeStore, Requests: p.homeQueue, Inbox: &web.Inbox{}, PeerURL: p.workURL, DoorOnly: true,
		Label: "家庭モード", PeerLabel: "仕事モード", People: "ご家族"}
	var err error
	if workHandler, err = p.work.Handler(); err != nil {
		t.Fatal(err)
	}
	if homeHandler, err = p.home.Handler(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LACIA_API", "")
	t.Setenv("LACIA_HANDOFF_API", "")
	return p
}

// onWork makes the lacia command run as on the work side, and onHome as on
// the home side.
func (p *peerServers) onWork(t *testing.T) { t.Setenv("LACIA_API", p.workURL) }
func (p *peerServers) onHome(t *testing.T) { t.Setenv("LACIA_API", p.homeURL) }

// history is the log of a task on the work side.
func (p *peerServers) history(t *testing.T, id string) string {
	t.Helper()
	got, err := p.workStore.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(p.workStore.Root(), got.Dir, task.HistoryFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// handoff runs `lacia handoff` on the home side and returns the work side's
// task it went to, as the command prints it, and the whole output.
func (p *peerServers) handoff(t *testing.T, args ...string) (string, string) {
	t.Helper()
	p.onHome(t)
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	usual := os.Stdout
	os.Stdout = out
	runErr := runHandoff(args)
	os.Stdout = usual
	if runErr != nil {
		t.Fatalf("lacia handoff %v: %v", args, runErr)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`相手のタスクは(T\d+)です。`).FindStringSubmatch(string(data))
	if m == nil {
		t.Fatalf("lacia handoff printed %q", data)
	}
	return m[1], string(data)
}

// The task about a message, as the home side reads it in what arrived.
var aboutTask = regexp.MustCompile(`仕事モードのタスク(T\d+)についての話です。`)

// A message goes from work to home, and a handoff from home to work, through
// the lacia command and both servers. A handoff joins the task a message was
// about when it names that task, and becomes a new task otherwise.
func TestPeersTalkBothWays(t *testing.T) {
	p := startPeers(t)
	ctx := context.Background()
	matter, err := p.workStore.Create(task.NewTask{Area: "work", Title: "旅行のしおりを直す"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.workStore.SetStatus(matter.ID, task.Review, "local-claude", ""); err != nil {
		t.Fatal(err)
	}

	// Work tells home about a task.
	p.onWork(t)
	if err := runPeer([]string{"tell", "--id", "m-shiori001", "--task", matter.ID, "集合時刻を9時に直したしおりを、ご家族に確かめていただけますか。"}); err != nil {
		t.Fatalf("lacia peer tell: %v", err)
	}
	arrived, ok := p.homeQueue.Get("inbox-m-shiori001")
	if !ok || arrived.From != "仕事モードのレイシア" || !strings.HasSuffix(arrived.Text, "集合時刻を9時に直したしおりを、ご家族に確かめていただけますか。") {
		t.Fatalf("on the home side: %+v", arrived)
	}
	m := aboutTask.FindStringSubmatch(arrived.Text)
	if m == nil || m[1] != matter.ID {
		t.Fatalf("the home side cannot tell the task from %q", arrived.Text)
	}
	if told, _ := p.sent.Get("m-shiori001"); told.TaskID != matter.ID || told.Status != request.Queued {
		t.Errorf("record of the message on the work side: %+v", told)
	}
	if !strings.Contains(p.history(t, matter.ID), "家庭モードへ伝えました") {
		t.Errorf("history of %s: %s", matter.ID, p.history(t, matter.ID))
	}
	// Home answers, and the answer comes back the way the server sends it.
	done, _ := p.homeQueue.Resolve(arrived.ID, request.Done, "ご家族にお伝えしました。", "", false)
	web.ReplyToPeer(ctx, nil, p.workURL, p.homeQueue, done)
	if told, _ := p.sent.Get("m-shiori001"); told.Status != request.Done || told.Reply != "ご家族にお伝えしました。" {
		t.Errorf("reply on the work side: %+v", told)
	}

	// A later answer from the family, handed back with --task, joins the
	// history of the task. No task is made, and the status stays.
	before := len(p.workStore.List())
	got, out := p.handoff(t, "--id", "h-shiori001", "--title", "しおりへのお返事", "--from", "Xさん", "--task", m[1], "9時で大丈夫です。")
	if got != matter.ID || strings.Contains(out, "新しいタスクとして") {
		t.Fatalf("lacia handoff --task %s went to %s: %s", m[1], got, out)
	}
	if log := p.history(t, matter.ID); !strings.Contains(log, "9時で大丈夫です。") || !strings.Contains(log, "Xさんから「しおりへのお返事」という依頼がありました。") {
		t.Errorf("history of %s: %s", matter.ID, log)
	}
	if now, _ := p.workStore.Get(matter.ID); now.Status != task.Review || len(p.workStore.List()) != before {
		t.Errorf("status = %s, tasks %d -> %d", now.Status, before, len(p.workStore.List()))
	}
	asked, ok := p.workQueue.Get("handoff-h-shiori001")
	if !ok || asked.TaskID != matter.ID || asked.StatusPolicy != request.KeepStatus || !strings.Contains(asked.Text, "タスクの状態は変えていません") {
		t.Errorf("request on the work side: %+v", asked)
	}
	// Sent again with the same id, it is taken once.
	p.handoff(t, "--id", "h-shiori001", "--title", "しおりへのお返事", "--from", "Xさん", "--task", m[1], "9時で大丈夫です。")
	if n := strings.Count(p.history(t, matter.ID), "9時で大丈夫です。"); n != 1 || len(p.workStore.List()) != before {
		t.Errorf("sent again: %d entries, %d tasks", n, len(p.workStore.List()))
	}

	// Without --task, a handoff is a new task.
	fresh, out := p.handoff(t, "--id", "h-newone01", "--title", "宿の支払い", "--from", "Xさん", "残金の支払いが要ります。")
	if fresh == matter.ID || strings.Contains(out, "新しいタスクとして") {
		t.Fatalf("lacia handoff went to %s: %s", fresh, out)
	}
	if made, _ := p.workStore.Get(fresh); made.Title != "宿の支払い" || made.Status != task.Doing || strings.Contains(p.history(t, matter.ID), "残金の支払いが要ります。") {
		t.Errorf("new task = %+v", made)
	}

	// A task no message was about, and a closed one, are not joined: the
	// handoff is a new task, and the command says so.
	quiet, err := p.workStore.Create(task.NewTask{Area: "work", Title: "伝言を送っていないタスク"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.workStore.SetStatus(matter.ID, task.Done, "Web", ""); err != nil {
		t.Fatal(err)
	}
	for i, ref := range []string{quiet.ID, matter.ID, "T9999"} {
		before := len(p.workStore.List())
		got, out := p.handoff(t, "--id", "h-other00"+string(rune('1'+i)), "--title", "別の用件", "--from", "Xさん", "--task", ref, "別の内容です。")
		if got == quiet.ID || got == matter.ID || len(p.workStore.List()) != before+1 || !strings.Contains(out, ref+"は、伝言が届いた開いているタスクではないので、新しいタスクとして引き継ぎました。") {
			t.Errorf("--task %s went to %s, tasks %d -> %d: %s", ref, got, before, len(p.workStore.List()), out)
		}
	}
	for _, id := range []string{quiet.ID, matter.ID} {
		if strings.Contains(p.history(t, id), "別の内容です。") {
			t.Errorf("%s was written to", id)
		}
	}
}
