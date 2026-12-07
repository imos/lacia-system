package main

import (
	"path/filepath"
	"testing"

	"github.com/imos/lacia-system/internal/effect/program"
)

func TestToolVersionReadsTheFirstLine(t *testing.T) {
	tool := fakeScript(t, filepath.Join(t.TempDir(), "tool"), "#!/bin/sh\necho 'tool 1.2.3'\necho more\n")
	_, version, err := toolVersion(t.Context(), program.Codex(tool))
	if err != nil || version != "tool 1.2.3" {
		t.Fatalf("got %q %v", version, err)
	}
}
