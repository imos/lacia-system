package entra

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type checkPage struct {
	Page
	value screen
}

func (p checkPage) Eval(_ context.Context, _ string, out any) error {
	*out.(*screen) = p.value
	return nil
}

func TestCheckDistinguishesSignInFromUnconfirmed(t *testing.T) {
	for _, tc := range []struct {
		screen screen
		want   string
	}{
		{screen{URL: DefaultStart, Kind: "apps"}, "assigned_app_visible"},
		{screen{URL: DefaultStart, Kind: "apps_unconfirmed"}, "apps_not_confirmed"},
		{screen{URL: LoginHost, Kind: "loading"}, "sign_in_required"},
		{screen{URL: federatedLoginOrigin, Kind: "loading"}, "sign_in_required"},
		{screen{URL: "https://myapps.microsoft.com.example.org", Kind: "apps"}, "apps_not_confirmed"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
		got, _ := checkApps(ctx, checkPage{value: tc.screen}, time.Millisecond)
		cancel()
		if got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.screen, got, tc.want)
		}
	}
}

// TestCheckOnlyVisitsMyAppsInTheSourceContext runs Check against a fake
// Chrome with several profiles (browser contexts). Check must create the
// check tab in the sign-in tab's own profile, read nothing when the new tab
// lands in another profile, and say plainly which of these went wrong.
func TestCheckOnlyVisitsMyAppsInTheSourceContext(t *testing.T) {
	read := []string{"source/context", "source/create", "probe/context", "probe/focus", "probe/navigate", "probe/read", "source/close"}
	for _, tc := range []struct {
		name, sourceContext, probeContext string
		createFails                       bool
		want                              []string
		reason                            string
	}{
		{"same context", "original", "original", false, read, ""},
		{"source in a second profile", "second", "second", false, read, ""},
		{"different context with a signed-in page", "original", "other", false, []string{"source/context", "source/create", "probe/context", "source/close"}, "profile_mismatch"},
		{"missing new context", "original", "", false, []string{"source/context", "source/create", "probe/context", "source/close"}, "profile_mismatch"},
		{"missing source context", "", "original", false, []string{"source/context"}, "source_closed"},
		{"check tab not created", "original", "original", true, []string{"source/context", "source/create"}, "check_tab_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			record := func(call string) {
				mu.Lock()
				defer mu.Unlock()
				calls = append(calls, call)
			}
			// My Apps draws its app list only in a page that is shown or
			// emulates focus. A background tab is never shown.
			focused, navigatedFocused := false, false
			serve := func(w http.ResponseWriter, r *http.Request) {
				if id, ok := strings.CutPrefix(r.URL.Path, "/json/close/"); ok {
					record("close/" + id)
					return
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.CloseNow()
				target := strings.TrimPrefix(r.URL.Path, "/devtools/page/")
				ctx := r.Context()
				for {
					var request struct {
						ID     int
						Method string
						Params map[string]any
					}
					if wsjson.Read(ctx, conn, &request) != nil {
						return
					}
					var result any
					var failure string
					switch request.Method {
					case "Target.getTargetInfo":
						record(target + "/context")
						browserContext := tc.sourceContext
						if target == "probe" {
							browserContext = tc.probeContext
						}
						if browserContext == "" {
							failure = "No target with given id found"
							break
						}
						result = map[string]any{"targetInfo": map[string]string{"targetId": target, "type": "page", "browserContextId": browserContext}}
					case "Target.createTarget":
						record(target + "/create")
						if request.Params["url"] != "about:blank" || request.Params["background"] != true || request.Params["browserContextId"] != tc.sourceContext {
							t.Error("expected a new background tab in the sign-in tab's profile, without navigating to a site")
						}
						if tc.createFails {
							failure = "Failed to create a target"
							break
						}
						result = map[string]string{"targetId": "probe"}
					case "Target.closeTarget":
						record(target + "/close")
						if request.Params["targetId"] != "probe" {
							t.Error("expected to close only the new probe tab")
						}
						result = map[string]bool{"success": true}
					case "Emulation.setFocusEmulationEnabled":
						record(target + "/focus")
						focused = request.Params["enabled"] == true
						result = map[string]string{}
					case "Page.navigate":
						record(target + "/navigate")
						if request.Params["url"] != DefaultStart {
							t.Error("expected only the fixed My Apps URL")
						}
						navigatedFocused = focused
						result = map[string]string{}
					case "Runtime.evaluate":
						record(target + "/read")
						if request.Params["expression"] != checkScreen {
							t.Error("unexpected page script")
						}
						kind := "apps_unconfirmed"
						if navigatedFocused {
							kind = "apps"
						}
						result = map[string]any{"result": map[string]any{"value": screen{URL: DefaultStart, Kind: kind}}}
					default:
						t.Errorf("unexpected CDP request: %s", request.Method)
						result = json.RawMessage(`{}`)
					}
					reply := map[string]any{"id": request.ID, "result": result}
					if failure != "" {
						reply = map[string]any{"id": request.ID, "error": map[string]string{"message": failure}}
					}
					if wsjson.Write(ctx, conn, reply) != nil {
						return
					}
				}
			}
			server := httptest.NewServer(http.HandlerFunc(serve))
			defer server.Close()
			source := &Tab{browser: Browser{Base: server.URL}, id: "source", ws: "ws" + strings.TrimPrefix(server.URL, "http") + "/devtools/page/source"}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			st := Check(ctx, source)
			if st.Done != (tc.reason == "") || st.AttemptID == "" {
				t.Errorf("unexpected status: %+v", st)
			}
			if tc.reason != "" && (st.Message == "" || st.Message != probeMessages[tc.reason]) {
				t.Errorf("message = %q, want the one for %s", st.Message, tc.reason)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("got %v, want %v", calls, tc.want)
			}
		})
	}
}

func TestProbeFailureReasonsHaveMessages(t *testing.T) {
	for _, err := range []error{errSourceGone, errProfileMismatch, errProbeUnavailable, errors.New("other")} {
		if probeMessages[probeFailure(err)] == "" {
			t.Errorf("%v: no message for %q", err, probeFailure(err))
		}
	}
}
