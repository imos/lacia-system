package main

import (
	"time"

	"github.com/imos/lacia-system/internal/agent"
)

// startMirrors keeps the mirrors the file of the machine names up to date,
// as lacia agent does on a machine, such as the copy of the family's
// records a server of work reads. Those that failed agent.KeepAlertAfter
// times in a row are told on every page. A server whose file names none
// does nothing.
func (s *serveRun) startMirrors() {
	path := *s.c.str("config")
	if path == "" {
		return
	}
	kept := keptLacias(path, s.dir)
	if len(kept) == 0 {
		return
	}
	keeper := &agent.Keeper{Files: s.state, Name: "mirrors.json"}
	previous := s.server.Notice
	s.server.Notice = func() string {
		text := ""
		if previous != nil {
			text = previous()
		}
		for _, n := range mirrorNotices(kept, keeper.Status(), "", "サーバーのログ") {
			if text != "" {
				text += " "
			}
			text += n.Title + "。" + n.Body
		}
		return text
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := time.Now(); ; {
			keeper.Tick(s.ctx, now, kept)
			select {
			case <-s.ctx.Done():
				return
			case now = <-ticker.C:
			}
		}
	}()
}
