package entra

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePage plays the screens in order: a click moves to the next one.
type fakePage struct {
	mu      sync.Mutex
	screens []screen
	typed   []string // "url|text"
}

func (p *fakePage) current() screen {
	if len(p.screens) == 0 {
		return screen{URL: "https://myapps.microsoft.com/", Kind: "apps"}
	}
	return p.screens[0]
}

func (p *fakePage) Eval(_ context.Context, script string, out any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var v any
	switch {
	case script == readScreen:
		v = p.current()
	default: // clicks
		if len(p.screens) > 0 {
			p.screens = p.screens[1:]
		}
		v = true
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}

func (p *fakePage) Fill(_ context.Context, _, text string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !strings.HasPrefix(p.current().URL, LoginHost) {
		return false, nil
	}
	p.typed = append(p.typed, p.current().URL+"|"+text)
	return true, nil
}

func run(t *testing.T, p *fakePage, during func(*Session)) Status {
	t.Helper()
	s := NewSession()
	s.Poll = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx, p, "a@example.com", "secret"); close(done) }()
	if during != nil {
		during(s)
	}
	<-done
	return s.Status()
}

const login = LoginHost + "common/oauth2/authorize"

func TestSignInWithNumber(t *testing.T) {
	p := &fakePage{screens: []screen{
		{URL: login, Kind: "email"},
		{URL: login, Kind: "password"},
		{URL: login, Kind: "number", Number: "42"},
	}}
	s := NewSession()
	s.Poll = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx, p, "a@example.com", "secret"); close(done) }()
	for s.Status().Number != "42" {
		time.Sleep(time.Millisecond)
	}
	// The owner approves: the page moves on to "stay signed in", then to the app portal.
	p.mu.Lock()
	p.screens = []screen{{URL: login, Kind: "stay"}}
	p.mu.Unlock()
	<-done
	st := s.Status()
	if !st.Done || st.Running {
		t.Fatalf("status = %+v, want done", st)
	}
	want := []string{login + "|a@example.com", login + "|secret"}
	if strings.Join(p.typed, ",") != strings.Join(want, ",") {
		t.Errorf("typed %q, want %q", p.typed, want)
	}
}

func TestPasswordOnlyOnLoginHost(t *testing.T) {
	p := &fakePage{screens: []screen{{URL: "https://evil.example/login", Kind: "password"}}}
	st := run(t, p, nil)
	for _, typed := range p.typed {
		if strings.Contains(typed, "secret") {
			t.Fatalf("password typed into %q", typed)
		}
	}
	if !st.Handoff {
		t.Errorf("status = %+v, want a handoff", st)
	}
}

func TestWrongPasswordIsNotRetried(t *testing.T) {
	p := &fakePage{screens: []screen{{URL: login, Kind: "password"}, {URL: login, Kind: "password", Error: true}}}
	st := run(t, p, nil)
	if !st.Failed || !strings.Contains(st.Message, "受け付けられませんでした") {
		t.Errorf("status = %+v, want failed with a password rejection", st)
	}
	n := 0
	for _, typed := range p.typed {
		if strings.HasSuffix(typed, "|secret") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("password typed %d times, want once", n)
	}
}

func TestOneTimeCode(t *testing.T) {
	p := &fakePage{screens: []screen{{URL: login, Kind: "code"}}}
	st := run(t, p, func(s *Session) {
		for !s.Status().NeedCode {
			time.Sleep(time.Millisecond)
		}
		s.Code(" 123456 ")
	})
	if !st.Done {
		t.Errorf("status = %+v, want done", st)
	}
	if len(p.typed) != 1 || p.typed[0] != login+"|123456" {
		t.Errorf("typed %q", p.typed)
	}
}

func TestUnknownScreenHandsOff(t *testing.T) {
	p := &fakePage{screens: []screen{{URL: login, Kind: "unknown"}}}
	if st := run(t, p, nil); !st.Handoff {
		t.Errorf("status = %+v, want a handoff", st)
	}
}

func TestFillScriptChecksExactDocumentOrigin(t *testing.T) {
	if !strings.Contains(fillLoginField, "if (this.location.origin !== '"+loginOrigin+"') return false;") {
		t.Error("the fill script must refuse pages outside the sign-in origin")
	}
}

func TestAssignedAppsAreMyAppsLauncherLinks(t *testing.T) {
	// Real My Apps draws each assigned app as a link to the launcher's
	// sign-in API. The suite header's O365_AppTile_ links exist only while
	// its app menu is open, so they must not decide the result (T1432).
	want := `a[href^="https://launcher.myapps.microsoft.com/api/signin/"]`
	for name, script := range map[string]string{"readScreen": readScreen, "checkScreen": checkScreen} {
		if !strings.Contains(script, want) {
			t.Errorf("%s does not look for the My Apps launcher links", name)
		}
		if strings.Contains(script, "O365_AppTile_") {
			t.Errorf("%s still looks for the suite header's app menu", name)
		}
	}
}

func TestMicrosoftLoginHandsOffToTheOpenTab(t *testing.T) {
	p := &fakePage{screens: []screen{
		{URL: login, Kind: "email"},
		// Even if this tab is mistaken for a password screen, stop and
		// leave it to the owner because its origin is different.
		{URL: federatedLoginOrigin + "/", Kind: "password"},
	}}
	st := run(t, p, nil)
	if !st.Handoff || st.Done || st.Running || st.NeedCode || st.Number != "" ||
		!strings.Contains(st.Message, "開いたタブを残しています") {
		t.Fatalf("status = %+v", st)
	}
	if got := p.typed; len(got) != 1 || got[0] != login+"|a@example.com" {
		t.Fatalf("typed %v, want only the email on the original page", got)
	}
}

func TestOnlySignedInAppsIsSuccess(t *testing.T) {
	for _, tc := range []struct {
		name     string
		page     screen
		wantDone bool
	}{
		{"Microsoft login redirect", screen{URL: "https://login.microsoft.com/", Kind: "federated_login"}, false},
		{"portal without assigned app", screen{URL: DefaultStart, Kind: "apps_unconfirmed"}, false},
		{"wrong origin with app marker", screen{URL: "https://example.com/", Kind: "apps"}, false},
		{"similar origin with app marker", screen{URL: "https://myapps.microsoft.com.example.com/", Kind: "apps"}, false},
		{"app portal with assigned app", screen{URL: DefaultStart, Kind: "apps"}, true},
		{"alternate portal with assigned app", screen{URL: alternateAppsOrigin + "/", Kind: "apps"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fakePage{screens: []screen{{URL: login, Kind: "password"}, tc.page}}
			st := run(t, p, nil)
			if st.Done != tc.wantDone || st.Handoff == tc.wantDone || st.Running {
				t.Fatalf("status = %+v, want done = %v and handoff = %v", st, tc.wantDone, !tc.wantDone)
			}
		})
	}
}

func TestDiagnosticScreenDoesNotRetainSensitiveURLParts(t *testing.T) {
	for _, tc := range []struct {
		page screen
		want browserScreen
	}{
		{screen{URL: login + "?token=secret#fragment", Kind: "password", Number: "42"}, browserScreen{host: "login.microsoftonline.com", path: "/common/oauth2/authorize", kind: "password"}},
		{screen{URL: LoginHost + "a@example.com/token", Kind: "unknown"}, browserScreen{host: "login.microsoftonline.com", kind: "unknown"}},
		{screen{URL: LoginHost, Kind: "a@example.com"}, browserScreen{host: "login.microsoftonline.com", path: "/", kind: "unknown"}},
		{screen{URL: "https://a.example.com/secret", Kind: "password"}, browserScreen{kind: "other_page"}},
		{screen{URL: "https://secret@login.microsoftonline.com/common/login", Kind: "password"}, browserScreen{kind: "other_page"}},
	} {
		if got := classify(tc.page); got != tc.want {
			t.Errorf("classify(%+v) = %+v, want %+v", tc.page, got, tc.want)
		}
	}
}

func TestAttemptIDIsUniqueAndAvailableInStatus(t *testing.T) {
	first, second := NewSession().Status(), NewSession().Status()
	if first.AttemptID == "" || second.AttemptID == "" || first.AttemptID == second.AttemptID {
		t.Fatal("expected two distinct diagnostic attempt IDs")
	}
}
