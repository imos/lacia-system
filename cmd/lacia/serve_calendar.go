package main

import (
	"context"
	"net"
	"path/filepath"
	"time"

	"github.com/imos/lacia-system/internal/calendar"
	"github.com/imos/lacia-system/internal/gcal"
	"github.com/imos/lacia-system/internal/web"
)

// openCalendarSnapshot decides whether the server shows a calendar. The
// server reads the calendars itself and keeps the served copy under its
// persistent state.
func (s *serveRun) openCalendarSnapshot() {
	c := s.c
	s.directCalendar = *c.str("site") != "" || *c.str("google-client") != "" || len(calendar.Scope) > 0
	s.snapshotState = &calendar.SnapshotState{Dir: s.state, Name: "calendar/snapshot.json"}
	if !s.directCalendar && !fileExists(s.snapshotState.Path()) {
		s.snapshotState = nil
		return
	}
	s.server.CalendarPath = s.snapshotState.Path()
}

// startCalendarFetcher makes the server read Google Calendar itself, once
// every calendar is connected.
func (s *serveRun) startCalendarFetcher() error {
	if !s.directCalendar {
		return nil
	}
	c, server := s.c, s.server
	site, googleClient := *c.str("site"), *c.str("google-client")
	clientID, clientSecret := "", ""
	if googleClient != "" {
		var err error
		if clientID, clientSecret, err = gcal.LoadClient(googleClient); err != nil {
			return err
		}
	} else if site == "" {
		// A build may provide a client for connections over loopback.
		clientID, clientSecret = gcal.DefaultClient()
	}
	// Google sends the user back to the public address, or, without
	// one, to this server on the loopback interface.
	_, port, _ := net.SplitHostPort(*c.str("addr"))
	gstore := &gcal.Store{Dir: s.state, Name: "secrets/gcal.json"}
	gclient := &gcal.Client{Endpoints: gcal.Google}
	// openCalendarSnapshot has made snapshotState, since the server reads
	// the calendars itself.
	fetcher := &gcal.Fetcher{Location: s.store.Location(), Store: gstore, Client: gclient, Path: server.CalendarPath, Publish: s.snapshotState.Publish, Overrides: resolvePath(s.dir, filepath.FromSlash(*c.str("calendar-overrides")))}
	kick := make(chan struct{}, 1)
	server.Calendars = &web.Calendars{Refresh: fetcher.Once, Store: gstore, Client: gclient, Site: site, Local: "http://127.0.0.1:" + port,
		ClientID: clientID, ClientSecret: clientSecret, Write: *c.on("calendar-write"), Readers: func() map[[2]string]string {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return fetcher.Readers(ctx)
		}, Connected: func() {
			fetcher.Forget()
			select {
			case kick <- struct{}{}:
			default:
			}
		}}
	go fetcher.Run(s.ctx, 10*time.Minute, kick)
	s.fetcher = fetcher
	return nil
}
