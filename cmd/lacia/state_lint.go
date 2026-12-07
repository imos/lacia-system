package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/imos/lacia-system/internal/caller"
	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/task"
)

// stateLintContext reads only an explicitly selected server state directory.
// Root and API settings do not identify the state belonging to that repository.
func stateLintContext(state string) (task.StateContext, error) {
	context := task.StateContext{Now: time.Now(), StaleAfter: caller.Active}
	if state == "" {
		return context, nil
	}
	path := filepath.Join(state, "sessions.json")
	if _, err := os.Stat(path); err != nil {
		return context, fmt.Errorf("会話の最終利用の記録を読めません: %w", err)
	}
	dir, err := disk.OpenTools(state)
	if err != nil {
		return context, fmt.Errorf("会話の最終利用の記録を読めません: %w", err)
	}
	defer dir.Close()
	registry, err := caller.OpenRegistry(dir, "sessions.json")
	if err != nil {
		return context, fmt.Errorf("会話の最終利用の記録を読めません: %w", err)
	}
	context.OwnerLast = map[string]time.Time{}
	for _, session := range registry.List() {
		context.OwnerLast[session.Key] = session.Last
	}
	return context, nil
}

// lintWaitingConditions asks the server, which knows the waits, handovers
// and requests that keep a task waiting. Without one, nothing else can.
func lintWaitingConditions(api apiClient, targets []task.Task) (map[string]string, error) {
	warnings := make(map[string]string)
	if !slices.ContainsFunc(targets, func(t task.Task) bool { return t.MissingWaitingCondition(false) }) {
		return nil, nil
	}
	if api != "" {
		err := api.readTask("/api/tasks/waiting-warnings", &warnings)
		return warnings, err
	}
	for _, t := range targets {
		if t.MissingWaitingCondition(false) {
			warnings[t.ID] = task.WaitingConditionWarning
		}
	}
	return warnings, nil
}
