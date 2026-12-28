package security

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// XrayFail2banFilter matches rejected Xray access messages written to stdout
// (journald). The message contains both the remote address and "rejected".
const XrayFail2banFilter = `[Definition]
failregex = ^.*from (?:[a-z]+:)?\[?<HOST>\]?:\d+ rejected\s+.*$
ignoreregex =
`

// Fail2banJailConfig is the jail.d file installed by SoloPanel.
func (m *Manager) Fail2banJailConfig() string {
	return fmt.Sprintf(`[DEFAULT]
ignoreip = 127.0.0.1/8 ::1
bantime = 1h
findtime = 10m
maxretry = 5
backend = systemd

[sshd]
enabled = true
journalmatch = _SYSTEMD_UNIT=ssh.service + _SYSTEMD_UNIT=sshd.service

[solopanel-xray]
enabled = true
filter = solopanel-xray
journalmatch = _SYSTEMD_UNIT=%s
`, m.xrayUnit())
}

func (m *Manager) ensureFail2ban(ctx context.Context) error {
	if m.fail2banPath() != "" {
		return nil
	}
	if err := m.installPackages(ctx, "fail2ban", "python3-systemd"); err != nil {
		return err
	}
	if m.fail2banPath() == "" {
		return fmt.Errorf("fail2ban-client не найден после установки")
	}
	return nil
}

func (m *Manager) fail2ban(ctx context.Context, args ...string) (string, error) {
	binary := m.fail2banPath()
	if binary == "" {
		return "", fmt.Errorf("fail2ban не установлен")
	}
	return m.run(ctx, binary, nil, args...)
}

func (m *Manager) systemctl(ctx context.Context, args ...string) (string, error) {
	binary := m.systemctlPath()
	if binary == "" {
		return "", fmt.Errorf("systemctl не найден")
	}
	return m.run(ctx, binary, nil, args...)
}

func (m *Manager) writeFail2banConfig() error {
	filterPath := filepath.Join(m.fail2banDir(), "filter.d", "solopanel-xray.conf")
	jailPath := filepath.Join(m.fail2banDir(), "jail.d", "solopanel.conf")
	if err := os.MkdirAll(filepath.Dir(filterPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(jailPath), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(filterPath, []byte(XrayFail2banFilter), 0o644); err != nil {
		return err
	}
	if err := writeAtomic(jailPath, []byte(m.Fail2banJailConfig()), 0o644); err != nil {
		return err
	}
	return nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".solopanel-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// EnableFail2ban installs fail2ban when needed, writes SSH and Xray jails and
// restarts the service. UFW is not touched.
func (m *Manager) EnableFail2ban(ctx context.Context) error {
	if err := m.ensureFail2ban(ctx); err != nil {
		return err
	}
	if err := m.writeFail2banConfig(); err != nil {
		return fmt.Errorf("запись конфигурации fail2ban: %w", err)
	}
	if output, err := m.systemctl(ctx, "enable", "fail2ban"); err != nil {
		return fmt.Errorf("systemctl enable fail2ban: %w (%s)", err, truncate(output, 600))
	}
	if output, err := m.systemctl(ctx, "restart", "fail2ban"); err != nil {
		return fmt.Errorf("systemctl restart fail2ban: %w (%s)", err, truncate(output, 600))
	}
	return nil
}

// DisableFail2ban stops and disables the fail2ban service but keeps its config.
func (m *Manager) DisableFail2ban(ctx context.Context) error {
	if m.fail2banPath() == "" {
		return nil
	}
	if output, err := m.systemctl(ctx, "disable", "--now", "fail2ban"); err != nil {
		return fmt.Errorf("systemctl disable --now fail2ban: %w (%s)", err, truncate(output, 600))
	}
	return nil
}

// Fail2banStatus reads service state and active jails.
func (m *Manager) Fail2banStatus(ctx context.Context) Fail2banStatus {
	status := Fail2banStatus{}
	if m.fail2banPath() == "" {
		return status
	}
	status.Installed = true
	activeOut, activeErr := m.systemctl(ctx, "is-active", "fail2ban")
	status.Active = strings.TrimSpace(activeOut) == "active"
	if activeErr != nil && !isKnownUnitState(activeOut) {
		status.Error = activeErr
	}
	enabledOut, enabledErr := m.systemctl(ctx, "is-enabled", "fail2ban")
	status.Enabled = strings.TrimSpace(enabledOut) == "enabled"
	if enabledErr != nil && !isKnownUnitState(enabledOut) && status.Error == nil {
		status.Error = enabledErr
	}
	if status.Active {
		output, err := m.fail2ban(ctx, "status")
		if err != nil {
			if status.Error == nil {
				status.Error = fmt.Errorf("fail2ban-client status: %w (%s)", err, truncate(output, 600))
			}
		} else {
			status.Jails = parseJailList(output)
		}
	}
	return status
}

func parseJailList(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		_, value, found := strings.Cut(line, "Jail list:")
		if !found {
			continue
		}
		var jails []string
		for _, item := range strings.Split(value, ",") {
			item = strings.TrimSpace(item)
			if item != "" {
				jails = append(jails, item)
			}
		}
		return jails
	}
	return nil
}

func isKnownUnitState(output string) bool {
	switch strings.TrimSpace(output) {
	case "active", "inactive", "failed", "activating", "deactivating", "enabled", "disabled", "static", "masked", "not-found":
		return true
	default:
		return false
	}
}
