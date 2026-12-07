package handover

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func sampleNotice() Handover {
	return Handover{
		ID: "H76168382e04f7271ba31f683", TaskID: "T1463", TaskTitle: "本体を簡単にする", Kind: KindNotice,
		From: "local-codex 4", Sender: "このタスクの受け持ちの会話",
		Then: "T1436の反映は21時以降にします。それまでは、仕事用のサーバーに触らないでください。",
		Do:   "21時より前に済ませたい作業があれば、返事をください。",
	}
}

func TestTheFirstLineSaysWhoAndWhatAndTheSecondWhatToDo(t *testing.T) {
	text := QueueMessage(sampleNotice(), "オーナーさん", true)
	lines := strings.Split(text, "\n")
	if lines[0] != "local-codex 4（このタスクの受け持ちの会話）から連絡（タスクT1463「本体を簡単にする」、H76168382e04f7271ba31f683）：T1436の反映は21時以降にします。" {
		t.Errorf("first line = %s", lines[0])
	}
	if lines[1] != "あなたがすること：21時より前に済ませたい作業があれば、返事をください。" {
		t.Errorf("second line = %s", lines[1])
	}
	if lines[2] != "それまでは、仕事用のサーバーに触らないでください。" {
		t.Errorf("body = %s", lines[2])
	}
	// Claude Code records the receipt in its hook: the message does not
	// ask for it first, and says what to do if it was not recorded.
	if strings.Contains(text, "最初に") || !strings.HasPrefix(lines[3], "（受け取りは、この会話のフックが記録します。") || !strings.Contains(lines[3], "新しい許可ではありません") {
		t.Errorf("last line = %s", lines[3])
	}
}

func TestCodexIsAskedForTheReceiptFirstOnTheSecondLine(t *testing.T) {
	notice := QueueMessage(sampleNotice(), "オーナーさん", false)
	if line := strings.Split(notice, "\n")[1]; !strings.HasPrefix(line, "あなたがすること：まず`lacia wait ack H76168382e04f7271ba31f683`で受け取りを記録してください。21時より前") {
		t.Errorf("notice second line = %s", line)
	}
	h := sampleNotice()
	h.Kind, h.Do = KindHandover, ""
	text := QueueMessage(h, "オーナーさん", false)
	if line := strings.Split(text, "\n")[1]; line != "あなたがすること：まず`lacia wait ack H76168382e04f7271ba31f683`を実行してください。断られたら（ほかの会話が先に受け取っていたら）、何もしません。このタスクの続きを引き継いで進めてください。" {
		t.Errorf("handover second line = %s", line)
	}
	if !strings.Contains(text, "この会話がタスクの担当になり") {
		t.Errorf("handover = %s", text)
	}
}

func TestTheServerSaysItIsTheServer(t *testing.T) {
	h := sampleNotice()
	h.From, h.Sender = "レイシア", SenderServer
	if got := h.SenderText(); got != "サーバー（自動の知らせ）" {
		t.Errorf("sender = %s", got)
	}
	h.From, h.Sender = "local-claude 2、local-codex から", ""
	if got := h.SenderText(); got != "local-claude 2" {
		t.Errorf("sender without a role = %s", got)
	}
}

// The message is relayed by a small model in Claude Code. A long body is
// cut, so that what it copies stays short.
func TestALongBodyIsCutShort(t *testing.T) {
	h := sampleNotice()
	h.Then = strings.Repeat("長い前置きが続きます", 40) + "。" + strings.Repeat("本文です。", 400)
	text := QueueMessage(h, "オーナーさん", true)
	if n := utf8.RuneCountInString(text); n > 1100 {
		t.Errorf("message has %d characters", n)
	}
	if !strings.Contains(text, "…（続きは`lacia wait show H76168382e04f7271ba31f683`で読めます）") || !strings.Contains(strings.Split(text, "\n")[0], "…") {
		t.Errorf("message = %s", text)
	}
}

func TestTheDefaultOfWhatToDo(t *testing.T) {
	h := sampleNotice()
	h.Do = ""
	if got := h.DoText(); got != "返事は要りません。いまの作業に関わるときだけ反映してください。" {
		t.Errorf("notice = %s", got)
	}
	h.Kind, h.WaitID = KindHandover, "W1"
	if got := h.DoText(); !strings.Contains(got, "待っていた処理") {
		t.Errorf("wait = %s", got)
	}
}

// On 2026-12-07, the relaying model (haiku) copied a body of the same
// sentence repeated with one sentence too many, three times out of three,
// while it copied ordinary bodies exactly. The hook then gives the server's
// copy.
func TestARelayThatChangedTheMessageIsCorrected(t *testing.T) {
	h := sampleNotice()
	arrived := QueueMessage(h, "オーナーさん", true)
	if got := RelayCorrection("<cross-session-message from=\"x\">"+arrived+"</cross-session-message>", h); got != "" {
		t.Errorf("intact message corrected: %s", got)
	}
	changed := strings.Replace(arrived, "触らないでください", "触ってください", 1)
	got := RelayCorrection(changed, h)
	if !strings.Contains(got, "中継のあいだに変わっていました") || !strings.Contains(got, "それまでは、仕事用のサーバーに触らないでください。") {
		t.Errorf("correction = %s", got)
	}
}
