package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartLogsStreamsLines(t *testing.T) {
	script := filepath.Join(t.TempDir(), "journalctl")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'line one\\nline two\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines := make(chan string, 10)
	stop, err := (&Manager{Journalctl: script}).StartLogs(ctx, "xray", func(line string) {
		lines <- line
	})
	if err != nil {
		t.Fatalf("StartLogs: %v", err)
	}
	defer stop()
	for _, expected := range []string{"line one", "line two"} {
		select {
		case got := <-lines:
			if got != expected {
				t.Fatalf("line = %q, want %q", got, expected)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %q", expected)
		}
	}
}
