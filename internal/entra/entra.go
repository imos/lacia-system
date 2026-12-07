// Package entra signs the nearby browser in to a Microsoft account (Entra
// ID) on the owner's behalf: it reads the sign-in page of
// login.microsoftonline.com screen by screen, types the address and the
// password the owner gave on the web page, and passes the second factor
// back to the owner. The password is typed once, only into a page of that
// host, and kept nowhere.
package entra

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// LoginHost is the only origin the password is typed into.
const loginOrigin = "https://login.microsoftonline.com"
const LoginHost = loginOrigin + "/"

// DefaultStart is opened when the settings name no page of their own.
const appsOrigin = "https://myapps.microsoft.com"
const DefaultStart = appsOrigin + "/"

const alternateAppsOrigin = "https://myapplications.microsoft.com"
const federatedLoginOrigin = "https://login.microsoft.com"

func isAppsOrigin(origin string) bool {
	return origin == appsOrigin || origin == alternateAppsOrigin
}

// Page is a tab of the browser.
type Page interface {
	Eval(ctx context.Context, script string, out any) error
	Fill(ctx context.Context, selector, text string) (bool, error)
}

// Status is what the web page shows of a sign-in.
type Status struct {
	AttemptID string
	Running   bool
	Message   string
	Number    string // the number to choose in the Authenticator app
	NeedCode  bool   // a one-time code is asked for
	Done      bool
	Failed    bool
	Handoff   bool // the owner is to go on in the screen of the browser
}

// Session is one sign-in. Its methods are safe to call from the pages
// while Run goes on.
type Session struct {
	mu    sync.Mutex
	st    Status
	codes chan string
	// Poll is how often the page is read; tests shorten it.
	Poll time.Duration
}

func NewSession() *Session {
	s := &Session{st: Status{AttemptID: rand.Text(), Running: true, Message: "ログインの画面を開いています。"}, codes: make(chan string, 1), Poll: time.Second}
	s.diagnose("start", "web_form", browserScreen{})
	return s
}

func (s *Session) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Session) set(change func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.st)
}

// Code passes the one-time code the owner typed on the web page.
func (s *Session) Code(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.st.Running || !s.st.NeedCode {
		return false
	}
	select {
	case s.codes <- strings.TrimSpace(code):
		return true
	default:
		return false
	}
}

type screen struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Number string `json:"number"`
	Error  bool   `json:"error"`
}

// assignedAppVisible reports whether My Apps shows a tile for an assigned
// app. Each tile is a link that signs in to the app through the My Apps
// launcher. The suite header's app launcher uses ids like O365_AppTile_,
// but those links are drawn only while that menu is open, so they say
// nothing about the apps assigned to the account.
const assignedAppVisible = `[...document.querySelectorAll('a[href^="` + appLauncherSignIn + `"]')].some(e => e.getClientRects().length !== 0)`

const appLauncherSignIn = "https://launcher.myapps.microsoft.com/api/signin/"

const readScreen = `(() => {
  const origin = location.origin;
  const u = origin + location.pathname;
  const vis = s => { const e = document.querySelector(s); return e && e.offsetParent !== null ? e : null; };
  const text = s => { const e = vis(s); return e ? e.innerText.trim() : ''; };
  if (origin === '` + appsOrigin + `' || origin === '` + alternateAppsOrigin + `') {
    // Assigned My Apps tiles are rendered in the signed-in portal.
    if (` + assignedAppVisible + `) {
      return {url: u, kind: 'apps'};
    }
    return {url: u, kind: document.readyState === 'complete' ? 'apps_unconfirmed' : 'loading'};
  }
  if (origin === '` + federatedLoginOrigin + `') {
    return {url: u, kind: document.readyState === 'complete' ? 'federated_login' : 'loading'};
  }
  if (origin !== '` + loginOrigin + `') {
    return {url: u, kind: document.readyState === 'complete' ? 'other_page' : 'loading'};
  }
  const error = Boolean(text('#usernameError') || text('#passwordError') || text('#idTD_Error') || text('.alert-error'));
  if (vis('#idRichContext_DisplaySign')) return {url: u, kind: 'number', number: text('#idRichContext_DisplaySign')};
  if (vis('input[name=otc]')) return {url: u, kind: 'code', error};
  if (vis('input[name=passwd]')) return {url: u, kind: 'password', error};
  if (vis('input[name=loginfmt]')) return {url: u, kind: 'email', error};
  if (vis('#KmsiCheckboxField') || vis('input[name=DontShowAgain]')) return {url: u, kind: 'stay'};
  if (vis('#tilesHolder') || vis('#otherTile')) return {url: u, kind: 'pick'};
  if (vis('#idDiv_SAOTCS_Proofs')) return {url: u, kind: 'choose'};
  if (vis('#idDiv_SAOTCAS_Title')) return {url: u, kind: 'approve'};
  if (error) return {url: u, kind: 'error'};
  return {url: u, kind: document.readyState === 'complete' ? 'unknown' : 'loading'};
})()`

func click(selector string) string {
	return `(() => { if (location.origin !== '` + loginOrigin + `') return false;
  const e = document.querySelector(` + quote(selector) + `); if (!e) return false; e.click(); return true; })()`
}

// pickAccount clicks the tile of the address, or "another account".
func pickAccount(email string) string {
	return `(() => { if (location.origin !== '` + loginOrigin + `') return false;
  const want = ` + quote(strings.ToLower(email)) + `;
  for (const e of document.querySelectorAll('[data-test-id]')) {
    if ((e.getAttribute('data-test-id') || '').toLowerCase() === want || (e.innerText || '').toLowerCase().includes(want)) { e.click(); return true; }
  }
  const other = document.querySelector('#otherTile'); if (other) { other.click(); return true; } return false; })()`
}

const chooseMethod = `(() => { if (location.origin !== '` + loginOrigin + `') return false;
  for (const v of ['PhoneAppNotification', 'PhoneAppOTP']) {
  const e = document.querySelector('[data-value="' + v + '"]'); if (e) { e.click(); return true; } } return false; })()`

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// driver holds what one run has done so far.
type driver struct {
	s        *Session
	page     Page
	email    string
	password string
	sent     map[string]bool
	last     browserScreen
	repeated int
}

// Run signs in. It returns when the sign-in is done, has failed, or is
// handed to the owner, or when ctx ends. The page is left as it is; the
// caller closes or shows it according to the status.
func (s *Session) Run(ctx context.Context, page Page, email, password string) {
	d := &driver{s: s, page: page, email: strings.TrimSpace(email), password: password, sent: map[string]bool{}}
	defer func() { d.password = "" }()
	tick := time.NewTicker(s.Poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			d.handoff("deadline", "時間内にログインを確認できませんでした。「ブラウザー」のページの画面で、続きを進めてください。")
			return
		case <-tick.C:
		}
		var sc screen
		if err := page.Eval(ctx, readScreen, &sc); err != nil {
			d.observe(browserScreen{kind: "unreadable"})
			continue
		}
		if d.step(ctx, sc) {
			return
		}
	}
}

// Fail ends the session before it ran, such as when no tab could be opened.
func (s *Session) Fail() {
	s.diagnose("failed", "open_browser", browserScreen{})
	s.finish(func(st *Status) {
		st.Failed, st.Message = true, "そばのブラウザーでログインの画面を開けませんでした。"
	})
}

func (s *Session) finish(change func(*Status)) {
	s.set(func(st *Status) {
		st.Running, st.Number, st.NeedCode = false, "", false
		select {
		case <-s.codes:
		default:
		}
		change(st)
	})
}

func (d *driver) fail(reason, message string) bool {
	d.s.diagnose("failed", reason, d.last)
	d.s.finish(func(st *Status) { st.Failed, st.Message = true, message })
	return true
}

func (d *driver) handoff(reason, message string) bool {
	d.s.diagnose("handoff", reason, d.last)
	d.s.finish(func(st *Status) { st.Handoff, st.Message = true, message })
	return true
}

func (d *driver) say(message string) {
	d.s.set(func(st *Status) { st.Message, st.Number, st.NeedCode = message, "", false })
}

// step acts on one reading of the page. It reports whether the run ends.
func (d *driver) step(ctx context.Context, sc screen) bool {
	current := classify(sc)
	d.observe(current)
	switch current.kind {
	case "loading":
		return false
	case "apps":
		d.s.diagnose("done", "assigned_app_visible", current)
		d.s.finish(func(st *Status) {
			st.Done, st.Message = true, "ログインが済みました。Microsoftのマイアプリを開けることを確認しました。"
		})
		return true
	case "apps_unconfirmed":
		if d.repeated >= 20 {
			return d.handoff("apps_not_visible", "Microsoftのマイアプリは開きましたが、ログイン後の画面を確認できませんでした。「ブラウザー」のページでご確認ください。")
		}
		return false
	case "federated_login":
		if d.repeated >= 5 {
			return d.handoff("microsoft_browser_required", "Microsoftの認証画面に進みました。開いたタブを残しています。「ブラウザー」のページで、その画面に出ている方法でログインを続けてください。")
		}
		return false
	case "other_page":
		if d.repeated >= 5 {
			return d.handoff("unexpected_page", "ログインの途中で別の画面に移りました。「ブラウザー」のページの画面で、続きを進めてください。")
		}
		return false
	case "email":
		if d.sent["email"] {
			if sc.Error {
				return d.fail("email_rejected", "メールアドレスが受け付けられませんでした。")
			}
			return false
		}
		d.sent["email"] = true
		d.say("メールアドレスを入力しています。")
		return d.enter(ctx, "input[name=loginfmt]", d.email, "#idSIButton9")
	case "pick":
		if !d.sent["pick"] {
			d.sent["pick"] = true
			var ok bool
			d.page.Eval(ctx, pickAccount(d.email), &ok)
		}
	case "password":
		if d.sent["password"] {
			if sc.Error {
				return d.fail("password_rejected", "パスワードが受け付けられませんでした。")
			}
			return false
		}
		d.sent["password"] = true
		d.say("パスワードを入力しています。")
		password := d.password
		d.password = ""
		return d.enter(ctx, "input[name=passwd]", password, "#idSIButton9")
	case "number":
		d.s.set(func(st *Status) {
			st.Number, st.NeedCode = sc.Number, false
			st.Message = "スマートフォンのAuthenticatorに出た確認で、この番号を選んで承認してください。"
		})
	case "approve":
		d.say("スマートフォンのAuthenticatorに出た確認を承認してください。")
	case "code":
		return d.code(ctx, sc)
	case "stay":
		if !d.sent["stay"] {
			d.sent["stay"] = true
			var ok bool
			d.page.Eval(ctx, click("#idSIButton9"), &ok)
		}
	case "choose":
		if d.sent["choose"] {
			return false
		}
		d.sent["choose"] = true
		var ok bool
		if d.page.Eval(ctx, chooseMethod, &ok); !ok {
			return d.handoff("method_unavailable", "この画面では、確認の方法を選べませんでした。「ブラウザー」のページの画面で、続きを進めてください。")
		}
	case "error":
		return d.fail("provider_error", "ログインの画面にエラーが出ました。「ブラウザー」のページでご確認ください。")
	default:
		if d.repeated >= 10 {
			return d.handoff("unknown_screen", "わたしが見分けられない画面になりました。「ブラウザー」のページの画面で、続きを進めてください。")
		}
	}
	return false
}

// enter types text into an input of the sign-in page and presses the button.
func (d *driver) enter(ctx context.Context, input, text, button string) bool {
	filled, err := d.page.Fill(ctx, input, text)
	if err != nil {
		return d.handoff("input_failed", "入力を確認できませんでした。「ブラウザー」のページでご確認ください。")
	}
	if !filled {
		return d.handoff("field_unavailable", "Microsoftの入力欄を確認できませんでした。「ブラウザー」のページの画面で、続きを進めてください。")
	}
	var ok bool
	if err := d.page.Eval(ctx, click(button), &ok); err != nil || !ok {
		return d.handoff("submit_unconfirmed", "入力後に画面が変わり、送信を確認できませんでした。「ブラウザー」のページでご確認ください。")
	}
	d.s.diagnose("submit", "provider_button_clicked", d.last)
	return false
}

func (d *driver) code(ctx context.Context, sc screen) bool {
	if d.sent["code"] {
		if sc.Error {
			return d.fail("code_rejected", "確認のコードが受け付けられませんでした。")
		}
		return false
	}
	d.s.set(func(st *Status) {
		st.NeedCode, st.Number = true, ""
		st.Message = "スマートフォンのAuthenticatorか、届いたメッセージにある確認のコードを入力してください。"
	})
	select {
	case <-ctx.Done():
		return false
	case code := <-d.s.codes:
		d.sent["code"] = true
		d.say("確認のコードを入力しています。")
		return d.enter(ctx, "input[name=otc]", code, "#idSubmit_SAOTCC_Continue")
	}
}
