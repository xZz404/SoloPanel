// Package security integrates SoloPanel with UFW and fail2ban.
package security

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/state"
)

const (
	defaultFail2banDir = "/etc/fail2ban"
	defaultXrayService = "xray"
)

// Manager controls UFW and fail2ban. Binary fields are injectable for tests.
type Manager struct {
	UFW            string
	Fail2banClient string
	Systemctl      string
	SSHD           string
	AptGet         string
	Store          *state.Store
	XrayService    string
	Fail2banDir    string
}

// New returns a manager configured with the system binaries.
func New(store *state.Store, xrayService string) *Manager {
	if strings.TrimSpace(xrayService) == "" {
		xrayService = defaultXrayService
	}
	return &Manager{
		UFW:            resolveBinary("ufw", "/usr/sbin/ufw", "/sbin/ufw"),
		Fail2banClient: resolveBinary("fail2ban-client", "/usr/bin/fail2ban-client"),
		Systemctl:      resolveBinary("systemctl", "/usr/bin/systemctl", "/bin/systemctl"),
		SSHD:           resolveBinary("sshd", "/usr/sbin/sshd"),
		AptGet:         resolveBinary("apt-get", "/usr/bin/apt-get"),
		Store:          store,
		XrayService:    xrayService,
		Fail2banDir:    defaultFail2banDir,
	}
}

func resolveBinary(names ...string) string {
	for _, name := range names {
		if name == "" {
			continue
		}
		if strings.ContainsRune(name, os.PathSeparator) {
			if info, err := os.Stat(name); err == nil && !info.IsDir() {
				return name
			}
			continue
		}
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func (m *Manager) ufwPath() string {
	return resolveBinary(m.UFW, "ufw", "/usr/sbin/ufw", "/sbin/ufw")
}

func (m *Manager) fail2banPath() string {
	return resolveBinary(m.Fail2banClient, "fail2ban-client", "/usr/bin/fail2ban-client")
}

func (m *Manager) systemctlPath() string {
	return resolveBinary(m.Systemctl, "systemctl", "/usr/bin/systemctl", "/bin/systemctl")
}

func (m *Manager) sshdPath() string {
	return resolveBinary(m.SSHD, "sshd", "/usr/sbin/sshd")
}

func (m *Manager) aptGetPath() string {
	return resolveBinary(m.AptGet, "apt-get", "/usr/bin/apt-get")
}

func (m *Manager) fail2banDir() string {
	if strings.TrimSpace(m.Fail2banDir) == "" {
		return defaultFail2banDir
	}
	return m.Fail2banDir
}

func (m *Manager) xrayUnit() string {
	service := strings.TrimSpace(m.XrayService)
	if service == "" {
		service = defaultXrayService
	}
	if !strings.HasSuffix(service, ".service") {
		service += ".service"
	}
	return service
}

func (m *Manager) run(ctx context.Context, binary string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	output, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err != nil {
		if text == "" {
			return "", fmt.Errorf("%s %s: %w", filepath.Base(binary), strings.Join(args, " "), err)
		}
		return text, fmt.Errorf("%s %s: %w: %s", filepath.Base(binary), strings.Join(args, " "), err, truncate(text, 1200))
	}
	return text, nil
}

func truncate(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

func (m *Manager) installPackages(ctx context.Context, packages ...string) error {
	if len(packages) == 0 {
		return nil
	}
	apt := m.aptGetPath()
	if apt == "" {
		return fmt.Errorf("apt-get не найден; установите пакеты вручную: %s", strings.Join(packages, " "))
	}
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	if output, err := m.run(ctx, apt, env, "update", "-y"); err != nil {
		return fmt.Errorf("apt-get update: %w (%s)", err, truncate(output, 600))
	}
	args := append([]string{"install", "-y", "--no-install-recommends"}, packages...)
	if output, err := m.run(ctx, apt, env, args...); err != nil {
		return fmt.Errorf("apt-get install %s: %w (%s)", strings.Join(packages, " "), err, truncate(output, 600))
	}
	return nil
}

// UFWStatus describes UFW state and the ports relevant to SoloPanel.
type UFWStatus struct {
	Installed    bool
	Active       bool
	ManagedPorts []string
	DesiredPorts []string
	SSHPorts     []int
	Error        error
}

// Fail2banStatus describes fail2ban state.
type Fail2banStatus struct {
	Installed bool
	Active    bool
	Enabled   bool
	Jails     []string
	Error     error
}

// Status is the combined security status.
type Status struct {
	UFW                 UFWStatus
	Fail2ban            Fail2banStatus
	XrayAccessToJournal bool
}

// Status gathers security information. cfg may be nil when config.json is
// unavailable; in that case UFW desired ports are computed without Xray ports.
func (m *Manager) Status(ctx context.Context, cfg *config.Config) Status {
	return Status{
		UFW:                 m.UFWStatus(ctx, cfg),
		Fail2ban:            m.Fail2banStatus(ctx),
		XrayAccessToJournal: XrayAccessToJournal(cfg),
	}
}

// XrayAccessToJournal reports whether Xray access messages are expected on
// stdout (and therefore in journald). The default log section does this unless
// access is explicitly redirected to a file or disabled.
func XrayAccessToJournal(cfg *config.Config) bool {
	if cfg == nil || len(cfg.Log) == 0 {
		return false
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(cfg.Log, &raw); err != nil {
		return false
	}
	access := ""
	if value, ok := raw["access"]; ok {
		_ = json.Unmarshal(value, &access)
	}
	if strings.EqualFold(strings.TrimSpace(access), "none") {
		return false
	}
	if strings.TrimSpace(access) != "" {
		return false
	}
	level := ""
	for _, key := range []string{"logLevel", "loglevel"} {
		if value, ok := raw[key]; ok {
			_ = json.Unmarshal(value, &level)
			break
		}
	}
	return !strings.EqualFold(strings.TrimSpace(level), "none")
}

// SSHPorts returns port 22 and any effective Port directives from sshd -T.
func (m *Manager) SSHPorts(ctx context.Context) []int {
	seen := map[int]bool{22: true}
	if sshd := m.sshdPath(); sshd != "" {
		if output, err := m.run(ctx, sshd, nil, "-T"); err == nil {
			for _, line := range strings.Split(output, "\n") {
				fields := strings.Fields(line)
				if len(fields) == 2 && strings.EqualFold(fields[0], "port") {
					if port, err := strconv.Atoi(fields[1]); err == nil && port > 0 && port <= 65535 {
						seen[port] = true
					}
				}
			}
		}
	}
	ports := make([]int, 0, len(seen))
	for port := range seen {
		ports = append(ports, port)
	}
	sortInts(ports)
	return ports
}
