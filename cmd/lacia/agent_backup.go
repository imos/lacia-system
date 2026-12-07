package main

import (
	"context"
	"io"
	"log/slog"
	"time"
)

// Retry after a busy server or a lost cluster connection without blocking the
// agent's notification and handover loops.
func runDailyBackup(ctx context.Context, target backupTarget, output io.Writer) {
	dir := target.defaultDir()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 2*time.Hour)
		err := target.takeBackup(attempt, dir, 7, false, true, output)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("daily backup", "error", err)
		}
		timer := time.NewTimer(15 * time.Minute)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
