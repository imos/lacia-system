package entra

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"time"
)

const checkScreen = `(() => {
  const origin = location.origin;
  if (origin === '` + appsOrigin + `' || origin === '` + alternateAppsOrigin + `') {
    return {url: origin, kind: ` + assignedAppVisible + ` ? 'apps' : 'apps_unconfirmed'};
  }
  if (origin === '` + loginOrigin + `' || origin === '` + federatedLoginOrigin + `') {
    return {url: origin, kind: 'loading'};
  }
  return {kind: 'loading'};
})()`

// Check verifies the signed-in state of the browser profile used by source.
// It reports the observed state and never enters credentials or clicks links.
func Check(ctx context.Context, source *Tab) Status {
	result := Status{AttemptID: rand.Text()}
	diagnoseAttempt(result.AttemptID, "start", "check_existing_profile", browserScreen{})
	if source == nil {
		result.Message = "Microsoftのログインに使ったタブを確認できません。「ブラウザーの画面で開く」から始めてください。"
		diagnoseAttempt(result.AttemptID, "check", "source_unavailable", browserScreen{})
		return result
	}
	defer source.Detach()
	probe, err := source.openProbe(ctx)
	if probe != nil {
		defer func() {
			closing, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if !source.closeProbe(closing, probe) {
				diagnoseAttempt(result.AttemptID, "cleanup", "check_tab_not_closed", browserScreen{})
			}
		}()
	}
	if err != nil {
		reason := probeFailure(err)
		result.Message = probeMessages[reason]
		diagnoseAttempt(result.AttemptID, "check", reason, browserScreen{})
		return result
	}
	outcome, last := checkApps(ctx, probe, time.Second)
	result.Done = outcome == "assigned_app_visible"
	switch outcome {
	case "assigned_app_visible":
		result.Message = "ログインしています。Microsoftのマイアプリに、割り当て済みのアプリが表示されました。"
	case "sign_in_required":
		result.Message = "Microsoftの認証画面に戻りました。「ブラウザー」で元のタブを開き、画面の案内に従ってください。"
	default:
		result.Message = "Microsoftのログイン状態を確認できませんでした。"
	}
	diagnoseAttempt(result.AttemptID, "check", outcome, last)
	return result
}

func checkApps(ctx context.Context, page Page, poll time.Duration) (string, browserScreen) {
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var last browserScreen
	for {
		select {
		case <-ctx.Done():
			if last.host == "login.microsoftonline.com" || last.host == "login.microsoft.com" {
				return "sign_in_required", last
			}
			return "apps_not_confirmed", last
		case <-tick.C:
		}
		var sc screen
		if page.Eval(ctx, checkScreen, &sc) != nil {
			if ctx.Err() == nil {
				last = browserScreen{kind: "unreadable"}
			}
			continue
		}
		last = classify(sc)
		if last.kind == "apps" {
			return "assigned_app_visible", last
		}
	}
}

var (
	// errSourceGone: the tab used to sign in is closed or no longer known.
	errSourceGone = errors.New("the sign-in tab is gone")
	// errProfileMismatch: the check tab is not in the sign-in tab's profile.
	errProfileMismatch = errors.New("the check tab's browser context differs from the sign-in tab")
	// errProbeUnavailable: Chrome could not prepare the check tab.
	errProbeUnavailable = errors.New("the check tab could not be prepared")
)

// probeMessages are shown on the web page for each reason of probeFailure.
var probeMessages = map[string]string{
	"source_closed":    "Microsoftのログインに使ったタブが見つかりません。タブが閉じられたか、ブラウザーが起動し直したようです。「ブラウザーの画面で開く」から始めてください。",
	"profile_mismatch": "確認用のタブが、ログインに使ったタブと別のChromeプロファイルに開かれたので、確認をやめました。別のプロファイルのログイン状態を読まないためです。もう一度確認しても同じときは、試行番号を担当者へ伝えてください。",
	"check_tab_failed": "ログインに使ったタブと同じChromeプロファイルに、確認用のタブを用意できませんでした。少し待ってから、もう一度確認してください。",
}

func probeFailure(err error) string {
	switch {
	case errors.Is(err, errSourceGone):
		return "source_closed"
	case errors.Is(err, errProfileMismatch):
		return "profile_mismatch"
	default:
		return "check_tab_failed"
	}
}

func (t *Tab) contextID(ctx context.Context) (string, error) {
	var reply struct {
		TargetInfo struct {
			Type             string
			TargetID         string `json:"targetId"`
			BrowserContextID string `json:"browserContextId"`
		} `json:"targetInfo"`
	}
	err := t.send(ctx, "Target.getTargetInfo", map[string]string{"targetId": t.id}, &reply)
	info := reply.TargetInfo
	if err != nil || info.Type != "page" || info.TargetID != t.id || info.BrowserContextID == "" {
		return "", errors.New("the tab's browser context is unknown")
	}
	return info.BrowserContextID, nil
}

// openProbe creates an empty background tab from the source's connection.
// Explicitly ask for its browser context, and also verify the new tab
// before allowing it to visit the sign-in check URL. The caller owns any
// non-nil tab returned, even when the check could not be started.
func (t *Tab) openProbe(ctx context.Context) (*Tab, error) {
	original, err := t.contextID(ctx)
	if err != nil {
		return nil, errSourceGone
	}
	ws, err := url.Parse(t.ws)
	if err != nil {
		return nil, errProbeUnavailable
	}
	var created struct {
		ID string `json:"targetId"`
	}
	if err := t.send(ctx, "Target.createTarget", map[string]any{
		"url": "about:blank", "background": true, "browserContextId": original,
	}, &created); err != nil {
		return nil, errProbeUnavailable
	}
	if created.ID == "" || created.ID == t.id {
		return nil, errProbeUnavailable
	}
	ws.Path = "/devtools/page/" + created.ID
	ws.RawPath = ""
	probe := &Tab{browser: t.browser, id: created.ID, ws: ws.String()}
	actual, err := probe.contextID(ctx)
	if err != nil || actual != original {
		return probe, errProfileMismatch
	}
	// A tab created in the background is never shown, and My Apps does not
	// draw its app list in a hidden page (T1432: 0 links after 20 seconds,
	// 40 at once after bringing the tab to the front). Let the page act as
	// focused and visible without taking the screen from the owner.
	if err := probe.send(ctx, "Emulation.setFocusEmulationEnabled", map[string]bool{"enabled": true}, nil); err != nil {
		return probe, errProbeUnavailable
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := probe.send(ctx, "Page.navigate", map[string]string{"url": DefaultStart}, &nav); err != nil || nav.ErrorText != "" {
		return probe, errProbeUnavailable
	}
	return probe, nil
}

// closeProbe closes the exact tab created by the check. Use the source
// connection so closing the probe does not interrupt the command's reply.
func (t *Tab) closeProbe(ctx context.Context, probe *Tab) bool {
	defer probe.Detach()
	var closed struct{ Success bool }
	if t.send(ctx, "Target.closeTarget", map[string]string{"targetId": probe.id}, &closed) == nil && closed.Success {
		return true
	}
	_, err := probe.browser.call(ctx, http.MethodGet, "/json/close/"+url.PathEscape(probe.id))
	return err == nil
}
