// Package system wraps systemd and /proc for the one Xray instance.
package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Manager controls the xray service and timer.
type Manager struct {
	Systemctl  string
	Journalctl string
	ProcRoot   string
}

// New returns a system manager using the system binaries.
func New() *Manager {
	return &Manager{Systemctl: "systemctl", Journalctl: "journalctl", ProcRoot: "/proc"}
}

// Status is a snapshot of the xray service.
type Status struct {
	Unit     string
	State    string
	SubState string
	MainPID  int
	Uptime   time.Duration
	RSSBytes uint64
}

// Active reports whether the unit is active.
func (s Status) Active() bool {
	return s.State == "active"
}

// StateString renders the service state.
func (s Status) StateString() string {
	if s.State == "" {
		return "unknown"
	}
	if s.SubState != "" {
		return s.State + " (" + s.SubState + ")"
	}
	return s.State
}

func (m *Manager) systemctl(ctx context.Context, args ...string) (string, error) {
	bin := m.Systemctl
	if bin == "" {
		bin = "systemctl"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	output, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

// ServiceStatus reads unit state, PID and resource usage.
func (m *Manager) ServiceStatus(ctx context.Context, service string) (Status, error) {
	status := Status{Unit: service}
	output, err := m.systemctl(ctx, "show", service, "--property=ActiveState,SubState,MainPID,ExecMainStartTimestampMonotonic")
	if err != nil {
		return status, fmt.Errorf("systemctl show %s: %w (%s)", service, err, output)
	}
	values := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		key, value, found := strings.Cut(line, "=")
		if found {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	status.State = values["ActiveState"]
	status.SubState = values["SubState"]
	if pid, err := strconv.Atoi(values["MainPID"]); err == nil && pid > 0 {
		status.MainPID = pid
	}
	if status.MainPID > 0 {
		status.RSSBytes = m.ProcessRSS(status.MainPID)
		status.Uptime = m.ProcessUptime(status.MainPID, values["ExecMainStartTimestampMonotonic"])
	}
	return status, nil
}

// Activate starts, stops or restarts a unit.
func (m *Manager) Activate(ctx context.Context, action, service string) error {
	if action != "start" && action != "stop" && action != "restart" {
		return fmt.Errorf("недопустимое действие %q", action)
	}
	output, err := m.systemctl(ctx, action, service)
	if err != nil {
		return fmt.Errorf("systemctl %s %s: %w (%s)", action, service, err, output)
	}
	return nil
}

// IsActive reports whether the unit is active.
func (m *Manager) IsActive(ctx context.Context, service string) (bool, error) {
	status, err := m.ServiceStatus(ctx, service)
	if err != nil {
		return false, err
	}
	return status.Active(), nil
}

// TimerStatus returns whether the timer is active and enabled.
func (m *Manager) TimerStatus(ctx context.Context, timer string) (active, enabled bool, err error) {
	output, runErr := m.systemctl(ctx, "is-active", timer)
	active = output == "active"
	if runErr != nil && output != "inactive" && output != "unknown" && output != "failed" {
		err = fmt.Errorf("systemctl is-active %s: %w (%s)", timer, runErr, output)
		return
	}
	output, _ = m.systemctl(ctx, "is-enabled", timer)
	enabled = output == "enabled"
	return active, enabled, nil
}

// SetTimer enables or disables and starts/stops the timer.
func (m *Manager) SetTimer(ctx context.Context, timer string, enable bool) error {
	action := "disable"
	if enable {
		action = "enable"
	}
	if output, err := m.systemctl(ctx, action, "--now", timer); err != nil {
		return fmt.Errorf("systemctl %s --now %s: %w (%s)", action, timer, err, output)
	}
	return nil
}

// LogsArgs returns the journalctl arguments for live logs.
func (m *Manager) LogsArgs(service string) []string {
	return []string{"-u", service, "-f", "-n", "200", "--no-pager"}
}

// ProcessRSS reads VmRSS from /proc/<pid>/status.
func (m *Manager) ProcessRSS(pid int) uint64 {
	data, err := os.ReadFile(filepath.Join(m.procRoot(), strconv.Itoa(pid), "status"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				return kb * 1024
			}
		}
	}
	return 0
}

// ProcessUptime calculates process uptime. systemd's monotonic timestamp is in
// microseconds and /proc/uptime is expressed in seconds since boot.
func (m *Manager) ProcessUptime(pid int, startMonotonic string) time.Duration {
	if start, err := strconv.ParseUint(strings.TrimSpace(startMonotonic), 10, 64); err == nil && start > 0 {
		if bootSeconds, ok := m.bootSeconds(); ok {
			startSeconds := float64(start) / 1_000_000
			uptime := bootSeconds - startSeconds
			if uptime > 0 {
				return time.Duration(uptime * float64(time.Second))
			}
		}
	}
	// Fall back to /proc/<pid>/stat with the conventional Linux CLK_TCK=100.
	data, err := os.ReadFile(filepath.Join(m.procRoot(), strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	text := string(data)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+2 >= len(text) {
		return 0
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) < 20 {
		return 0
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return 0
	}
	bootSeconds, ok := m.bootSeconds()
	if !ok {
		return 0
	}
	uptime := bootSeconds - float64(ticks)/100
	if uptime <= 0 {
		return 0
	}
	return time.Duration(uptime * float64(time.Second))
}

func (m *Manager) bootSeconds() (float64, bool) {
	data, err := os.ReadFile(filepath.Join(m.procRoot(), "uptime"))
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return seconds, true
}

func (m *Manager) procRoot() string {
	if m.ProcRoot == "" {
		return "/proc"
	}
	return m.ProcRoot
}

// RunInteractive runs journalctl attached to the terminal. It is used while the
// TUI is suspended; the caller restores the screen afterwards.
func (m *Manager) RunInteractive(ctx context.Context, service string, stdin *os.File, stdout, stderr *os.File) error {
	bin := m.Journalctl
	if bin == "" {
		bin = "journalctl"
	}
	cmd := exec.CommandContext(ctx, bin, m.LogsArgs(service)...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("journalctl: %w", err)
	}
	return nil
}

// HumanDuration renders a compact uptime.
func HumanDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	d = d.Round(time.Second)
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	minutes := int(d / time.Minute)
	seconds := int((d - time.Duration(minutes)*time.Minute) / time.Second)
	parts := make([]string, 0, 4)
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dд", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dч", hours))
	}
	if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dм", minutes))
	}
	if len(parts) == 0 || (days == 0 && hours == 0 && minutes == 0) {
		parts = append(parts, fmt.Sprintf("%dс", seconds))
	}
	return strings.Join(parts, " ")
}

// HumanBytes renders sizes with binary units.
func HumanBytes(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d Б", bytes)
	}
	div, exp := uint64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
