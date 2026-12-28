package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHumanDurationAndBytes(t *testing.T) {
	tests := []struct {
		input time.Duration
		want  string
	}{
		{0, "—"},
		{30 * time.Second, "30с"},
		{time.Hour + 2*time.Minute, "1ч 2м"},
		{24*time.Hour + time.Hour + 30*time.Second, "1д 1ч"},
	}
	for _, test := range tests {
		if got := HumanDuration(test.input); got != test.want {
			t.Errorf("HumanDuration(%v) = %q, want %q", test.input, got, test.want)
		}
	}
	if got := HumanBytes(1024); got != "1.0 KiB" {
		t.Errorf("HumanBytes(1024) = %q", got)
	}
	if got := HumanBytes(512); got != "512 Б" {
		t.Errorf("HumanBytes(512) = %q", got)
	}
	if got := HumanBytes(5 * 1024 * 1024); got != "5.0 MiB" {
		t.Errorf("HumanBytes(5 MiB) = %q", got)
	}
}

func TestProcessRSSAndUptime(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "123"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "123", "status"), []byte("Name:\txray\nVmRSS:\t  2048 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "uptime"), []byte("1000.50 999.00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "123", "stat"), []byte("123 (xray) S 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 50000 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{ProcRoot: root}
	if got := manager.ProcessRSS(123); got != 2048*1024 {
		t.Fatalf("ProcessRSS = %d", got)
	}
	// 1000.5s since boot minus 500.0s process monotonic time.
	uptime := manager.ProcessUptime(123, "500000000")
	if uptime < 499*time.Second || uptime > 501*time.Second {
		t.Fatalf("ProcessUptime = %v", uptime)
	}
	// Fallback path: 50000 ticks at 100 Hz = 500 seconds.
	fallback := manager.ProcessUptime(123, "")
	if fallback < 499*time.Second || fallback > 501*time.Second {
		t.Fatalf("fallback ProcessUptime = %v", fallback)
	}
	if manager.ProcessRSS(999) != 0 {
		t.Fatal("ProcessRSS for missing process should be 0")
	}
}

func TestServiceStatusParsesSystemctl(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "42"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "42", "status"), []byte("VmRSS:\t4096 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "uptime"), []byte("2000.00 1900.00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "systemctl")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
cat <<'EOF'
ActiveState=active
SubState=running
MainPID=42
ExecMainStartTimestampMonotonic=1000000000
EOF
`), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{Systemctl: script, ProcRoot: root}
	status, err := manager.ServiceStatus(context.Background(), "xray")
	if err != nil {
		t.Fatalf("ServiceStatus: %v", err)
	}
	if !status.Active() || status.StateString() != "active (running)" {
		t.Fatalf("status = %#v", status)
	}
	if status.MainPID != 42 || status.RSSBytes != 4096*1024 {
		t.Fatalf("pid/rss = %d/%d", status.MainPID, status.RSSBytes)
	}
	// 2000s uptime minus 1000s process start.
	if status.Uptime < 999*time.Second || status.Uptime > 1001*time.Second {
		t.Fatalf("uptime = %v", status.Uptime)
	}
	args := manager.LogsArgs("xray")
	if len(args) < 2 || args[0] != "-u" || args[1] != "xray" {
		t.Fatalf("LogsArgs = %#v", args)
	}
}
