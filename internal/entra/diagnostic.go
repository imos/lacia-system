package entra

import (
	"log"
	"net/url"
)

// browserScreen holds only values that can be written to the diagnostic log.
type browserScreen struct {
	kind string
	host string
	path string
}

func classify(sc screen) browserScreen {
	u, err := url.Parse(sc.URL)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return browserScreen{kind: "other_page"}
	}

	out := browserScreen{kind: "other_page"}
	switch origin := u.Scheme + "://" + u.Host; {
	case origin == loginOrigin:
		out.host = u.Host
		switch sc.Kind {
		case "email", "password", "number", "code", "approve", "stay", "pick", "choose", "error", "loading", "unknown":
			out.kind = sc.Kind
		default:
			out.kind = "unknown"
		}
	case origin == federatedLoginOrigin:
		out.host, out.kind = u.Host, "federated_login"
		if sc.Kind == "loading" {
			out.kind = "loading"
		}
	case isAppsOrigin(origin):
		out.host, out.kind = u.Host, "apps_unconfirmed"
		switch sc.Kind {
		case "loading", "apps":
			out.kind = sc.Kind
		}
	default:
		if sc.Kind == "loading" {
			out.kind = "loading"
		}
	}
	if out.host != "" {
		// Fixed paths only. Even a URL path can contain an account or token.
		switch u.EscapedPath() {
		case "/", "/common/login", "/common/oauth2/authorize", "/common/oauth2/v2.0/authorize",
			"/common/SAS/BeginAuth", "/common/SAS/ProcessAuth", "/common/SAS/EndAuth", "/kmsi":
			out.path = u.EscapedPath()
		}
	}
	return out
}

func (d *driver) observe(current browserScreen) {
	if d.repeated != 0 && d.last == current {
		d.repeated++
		return
	}
	d.last, d.repeated = current, 1
	d.s.diagnose("observe", "screen_changed", current)
}

func (s *Session) diagnose(stage, reason string, screen browserScreen) {
	diagnoseAttempt(s.Status().AttemptID, stage, reason, screen)
}

func diagnoseAttempt(attempt, stage, reason string, screen browserScreen) {
	log.Printf("entra attempt=%s stage=%s reason=%s screen=%s host=%s path=%s",
		attempt, stage, reason, screen.kind, screen.host, screen.path)
}
