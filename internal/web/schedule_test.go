package web

import (
	"net/http"
	"testing"
)

func TestLegacyScheduleLinksRetainHistoryQuery(t *testing.T) {
	_, h := setup(t)
	for src, want := range map[string]string{
		"/schedules":                      "/routines",
		"/schedules/github?month=2026-10": "/routines/github?month=2026-10",
	} {
		status, _, headers := get(t, h, src)
		if status != http.StatusPermanentRedirect || headers.Get("Location") != want {
			t.Fatalf("%s: got %d, %q; want redirect to %q", src, status, headers.Get("Location"), want)
		}
	}
}
