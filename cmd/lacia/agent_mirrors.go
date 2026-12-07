package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/agent"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/notify"
)

// keptLacias are the mirrors the file of the machine at path names, as the
// copies to keep up to date, but for the lacia at self, whose copy is kept
// by its own means.
func keptLacias(path, self string) []agent.Kept {
	var out []agent.Kept
	for _, l := range home.Lacias(os.Getenv, path) {
		if !l.Mirror || self != "" && home.SamePlace(l.Root, self) {
			continue
		}
		every, err := time.ParseDuration(l.Every)
		if err != nil || every <= 0 {
			every = agent.KeepEvery
		}
		out = append(out, agent.Kept{Name: l.Name, Label: l.Label, Dir: l.Root, Every: every})
	}
	return out
}

// mirrorNotices are the notices of the copies that could not be brought up
// to date agent.KeepAlertAfter times in a row, one for each run of
// failures. They are of the kind of the records' own copy, which the
// menu-bar app of every version shows.
func mirrorNotices(kept []agent.Kept, status map[string]agent.KeptState, site, logs string) []notify.Notice {
	var out []notify.Notice
	for _, c := range kept {
		s, ok := status[c.Name]
		if !ok || s.Alerted.IsZero() {
			continue
		}
		out = append(out, notify.Notice{
			ID:    "sync-mirror-" + c.Name + "-" + strconv.FormatInt(s.Alerted.UnixNano(), 10),
			Kind:  "sync",
			Title: fmt.Sprintf("読むためだけのレイシア（%s）の更新が止まっています", c.Label),
			Body: fmt.Sprintf("%sから、%sを%d回続けて最新にできていません。理由は、%sにあります。",
				s.Since.In(commandLocation()).Format("1月2日 15:04"), c.Dir, agent.KeepAlertAfter, logs),
			URL:     strings.TrimRight(site, "/") + "/",
			Fire:    float64(s.Alerted.Add(2 * time.Second).Unix()),
			Expires: float64(s.Alerted.Add(24 * time.Hour).Unix()),
		})
	}
	return out
}

// agentState is the directory of the state of lacia agent: local/runtime/agent
// of the lacia it serves, once the lacia has local/runtime, or else the
// directory it is given (--state), as the menu-bar app decides alike.
func agentState(given, tasksRepo string) string {
	if tasksRepo != "" {
		if runtime := home.Runtime(os.Getenv, tasksRepo); runtime == filepath.Join(tasksRepo, "local", "runtime") {
			return filepath.Join(runtime, "agent")
		}
	}
	return given
}
