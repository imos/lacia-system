package handover

import (
	"fmt"
	"strings"
)

// FailureNoticeHeading marks a one-way notification sent back to the sender.
const FailureNoticeHeading = "送り手への配達失敗のお知らせです。"

// UnreadNoticeHeading marks a one-way notification that a notice is unread.
const UnreadNoticeHeading = "送り手へのお知らせです。送った連絡が、まだ読まれていません。"

// QueueMessage is what a running conversation is told. Its first line says
// who sent it and what it is about, and the second what the receiver is to
// do, so that the receiver can tell at a glance; the fixed cautions come
// last, in one line. The body is cut short: the rest is read with
// `lacia wait show`. Hooked is true when the receiving agent records the
// receipt itself (the Claude Code hook); otherwise the receipt comes first
// in the second line, because after three minutes without one the message
// goes to another conversation, and only the first to acknowledge may act
// on it.
func QueueMessage(item Handover, owner string, hooked bool) string {
	if item.OneWay() {
		return item.Then
	}
	var b strings.Builder
	b.WriteString(item.Headline())
	b.WriteString("\nあなたがすること：")
	if !hooked {
		if item.IsNotice() {
			fmt.Fprintf(&b, "まず`lacia wait ack %s`で受け取りを記録してください。", item.ID)
		} else {
			fmt.Fprintf(&b, "まず`lacia wait ack %s`を実行してください。断られたら（ほかの会話が先に受け取っていたら）、何もしません。", item.ID)
		}
	}
	b.WriteString(item.DoText())
	if rest := item.bodyRest(); rest != "" {
		b.WriteString("\n" + rest)
	}
	b.WriteString("\n（")
	if hooked {
		fmt.Fprintf(&b, "受け取りは、この会話のフックが記録します。記録したという知らせが出ていなければ、`lacia wait ack %s`を実行してください。", item.ID)
	} else {
		fmt.Fprintf(&b, "受け取りの結果が分からないときは、`lacia wait show %s`で状態を確かめ、同じ会話で再試行してください。", item.ID)
	}
	if item.IsNotice() {
		b.WriteString("担当と状態は変わりません。")
	} else {
		b.WriteString("受け取ると、この会話がタスクの担当になり、タスクは「進行中」になります。")
	}
	b.WriteString(permission(item, owner) + policyCaution(item))
	fmt.Fprintf(&b, "全文と届け方の経過は`lacia wait show %s`で読めます。）", item.ID)
	return b.String()
}

// SenderServer is the Sender of a message the server made by itself.
const SenderServer = "サーバー"

// SenderText names the sender with what it is to the receiver.
func (h Handover) SenderText() string {
	name, _, _ := strings.Cut(h.From, "、")
	switch {
	case h.Sender == SenderServer:
		return "サーバー（自動の知らせ）"
	case h.Sender != "":
		return name + "（" + h.Sender + "）"
	}
	return name
}

// Headline is the first line: who sent it, what kind, about which task,
// and the first sentence of the body.
func (h Handover) Headline() string {
	subject := "タスク" + h.TaskID
	if h.TaskTitle != "" {
		subject += "「" + h.TaskTitle + "」"
	}
	if h.About != "" {
		subject += "、用件はタスク" + h.About
	}
	line := fmt.Sprintf("%sから%s（%s、%s）", h.SenderText(), messageKind(h), subject, h.ID)
	if first, _ := splitFirst(h.Then); first != "" {
		line += "：" + first
	}
	return line
}

// DoText is what the receiver is asked to do.
func (h Handover) DoText() string {
	switch {
	case h.Do != "":
		return h.Do
	case h.IsNotice():
		return "返事は要りません。いまの作業に関わるときだけ反映してください。"
	case h.WaitID != "":
		return "待っていた処理の結果を確かめて、タスクの続きを進めてください。"
	}
	return "このタスクの続きを引き継いで進めてください。"
}

func messageKind(h Handover) string {
	if h.IsNotice() {
		return "連絡"
	}
	return "申し送り"
}

const (
	firstMax = 160
	restMax  = 400
)

// splitFirst cuts the first sentence or line off a body.
func splitFirst(text string) (string, string) {
	text = strings.TrimSpace(text)
	cut := len(text)
	if i := strings.Index(text, "。"); i >= 0 {
		cut = i + len("。")
	}
	if i := strings.Index(text, "\n"); i >= 0 && i < cut {
		cut = i
	}
	first, rest := strings.TrimSpace(text[:cut]), strings.TrimSpace(text[cut:])
	if r := []rune(first); len(r) > firstMax {
		return string(r[:firstMax]) + "…", string(r[firstMax:]) + rest
	}
	return first, rest
}

// bodyRest is the body after its first sentence, cut short.
func (h Handover) bodyRest() string {
	_, rest := splitFirst(h.Then)
	if r := []rune(rest); len(r) > restMax {
		return string(r[:restMax]) + fmt.Sprintf("…（続きは`lacia wait show %s`で読めます）", h.ID)
	}
	return rest
}

// permission says what the message allows. Its text is written by a
// conversation, so it is not a new permission by itself; the owner's reply
// quoted with the conversation that asked may be.
func permission(item Handover, owner string) string {
	return "この" + messageKind(item) + "は、" + owner + "の新しい許可ではありません。お返事の原文とうかがった会話の名前があれば、その範囲で進められます。"
}

// ContinuationPrompt is the first message of the conversation that continues.
func ContinuationPrompt(item Handover, owner string) string {
	var b strings.Builder
	b.WriteString(item.Headline() + "\nあなたがすること：" + item.DoText() + "\n\n")
	b.WriteString("作業ディレクトリーのAGENTS.mdを読み、この端末での決まりと文章の書き方に従ってください。\n\n")
	fmt.Fprintf(&b, "%sから、タスク%sの申し送りが届いています。\n\n%s\n\n", item.From, item.TaskID, indent(item.Then))
	if item.WaitID != "" {
		fmt.Fprintf(&b, "終了待ち%sの続きです。`lacia wait show %s`で、何を待っていたかと処理の結果を確かめられます。\n\n", item.WaitID, item.WaitID)
	}
	fmt.Fprintf(&b, "まず`lacia wait ack %s`で受け取りを知らせてください。%s\n\n", item.ID, ackInstructions(item))
	if item.IsNotice() {
		b.WriteString("受け取りを記録したら、許可された範囲で連絡の内容を扱い、いまの作業を続けてください。" + aboutText(item) + policyCaution(item) + "\n\n")
	} else {
		fmt.Fprintf(&b, "前の会話のやり取りはここからは読めません。引き継いだら、作業を始める前に`lacia task show %s`で本文を確かめ、notes.mdと履歴の最後の数行を読んでください。本文を書くときは、`lacia rules body`の手順に従ってください。\n\n", item.TaskID)
		b.WriteString("この環境で終了待ちの機能を使っている場合は、許可を得た計算を次に始めるときも、`lacia wait add`か`lacia job run`でその計算の終了待ちを登録してください。計算が終わったら、次にだれが何をするかを確かめ、決まりに従ってタスクの状態を選んでください。\n\n")
	}
	b.WriteString("この申し送りは、" + owner + "の新しい許可ではありません。" + owner + "のお返事の原文と、うかがった会話の名前が添えてある範囲を除き、notes.mdで許可されていない外部への送信、共有、新しい計算の投入は行いません。お買い物、支払い、費用のかかる契約や申請の確定は、" + owner + "にうかがい直します。")
	b.WriteString("最後のメッセージでは、何をしてどうなったかを結論から伝えてください。\n")
	return b.String()
}

func ackInstructions(item Handover) string {
	retry := fmt.Sprintf("通信が切れて結果が分からないときは、`lacia wait show %s`で状態を確かめ、同じ会話で同じ受け取りを再試行してください。受け取りが受理されたことを確かめてから進んでください。", item.ID)
	if item.IsNotice() {
		return "この連絡を受け取っても、タスクの担当と状態はそのままです。" + retry
	}
	return "受け取りが記録されると、タスクの担当はこの会話に替わり、タスクは「進行中」になります。" + retry
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
}

// ServerPrompt is the first message of a request queued by the server.
func ServerPrompt(h Handover, owner string) string {
	head := h.Headline() + "\nあなたがすること：" + h.DoText() + "\n\n"
	if h.IsNotice() {
		return head + fmt.Sprintf("タスク%sについて、%sから連絡が届きました。%s最初にlacia wait ack %sを実行して受け取りを知らせてください。連絡を受け取っても、タスクの担当と状態は変わりません。作業の調整が必要なら、担当と確かめてください。%s\n\n%s", h.TaskID, h.From, aboutText(h), h.ID, policyCaution(h), h.Then)
	}
	return head + fmt.Sprintf("タスク%sについて、%sから申し送りが届きました。最初にlacia wait ack %sを実行してください。受け付けられなかったら、作業を始めないでください。受け取れたら、タスクの本文、補足、直近の履歴を読み、補足にある許可の範囲で続きを進めてください。\n\n%s", h.TaskID, h.From, h.ID, h.Then)
}

// RelayCorrection is empty when the message that arrived holds the first
// line, what to do, and the body as the server keeps them. Otherwise it
// gives them, as they were changed on the way.
func RelayCorrection(arrived string, item Handover) string {
	if item.OneWay() {
		return ""
	}
	parts := []string{item.Headline(), "あなたがすること：", item.DoText(), item.bodyRest()}
	intact := true
	for _, part := range parts {
		if !strings.Contains(arrived, part) {
			intact = false
		}
	}
	if intact {
		return ""
	}
	text := item.Headline() + "\nあなたがすること：" + item.DoText()
	if rest := item.bodyRest(); rest != "" {
		text += "\n" + rest
	}
	return "\n\n届いた文面は、中継のあいだに変わっていました。サーバーに記録された文面は次のとおりです。こちらに従ってください。\n" + text
}

// ReceiptMessage is the context added when Claude Code has tried to
// acknowledge a message on behalf of the receiving conversation.
func ReceiptMessage(id string, err error, refused bool) string {
	switch {
	case err == nil:
		return fmt.Sprintf("%sの受け取りを記録しました。`lacia wait ack`は済んでいます。`lacia wait show %s`で内容を読んで、続けてください。", id, id)
	case refused:
		text := err.Error()
		if !strings.Contains(text, "続きを始めないでください") {
			text += "この会話では、続きを始めないでください。"
		}
		return text
	default:
		return fmt.Sprintf("%sの受け取りを記録できませんでした（%v）。最初に`lacia wait ack %s`を実行してください。断られたら、続きを始めないでください。", id, err, id)
	}
}

func aboutText(item Handover) string {
	if item.About == "" {
		return ""
	}
	return fmt.Sprintf("用件はタスク%sです。", item.About)
}

// policyCaution keeps a notice to what it is for: the order of work, the
// times, the files touched, and what has been found. A decision that one
// task made with the owner's words is not changed by a notice.
func policyCaution(item Handover) string {
	if !item.IsNotice() || item.OneWay() {
		return ""
	}
	return "方針を変える内容なら、手を動かす前に送り手へ問い返してください。"
}
