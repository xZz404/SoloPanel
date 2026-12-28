package security

import (
	"context"
	"fmt"
	"strings"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/state"
)

// SyncResult describes a firewall synchronization.
type SyncResult struct {
	Enabled      bool
	Active       bool
	ManagedPorts []string
	Added        []string
	Removed      []string
}

func (m *Manager) ufw(ctx context.Context, args ...string) (string, error) {
	binary := m.ufwPath()
	if binary == "" {
		return "", fmt.Errorf("ufw не установлен")
	}
	return m.run(ctx, binary, nil, args...)
}

func (m *Manager) ufwActive(ctx context.Context) (installed, active bool, err error) {
	if m.ufwPath() == "" {
		return false, false, nil
	}
	output, err := m.ufw(ctx, "status")
	if err != nil {
		return true, false, err
	}
	return true, strings.Contains(strings.ToLower(output), "status: active"), nil
}

// UFWStatus reads UFW state and computes desired ports.
func (m *Manager) UFWStatus(ctx context.Context, cfg *config.Config) UFWStatus {
	sshPorts := m.SSHPorts(ctx)
	status := UFWStatus{
		SSHPorts:     sshPorts,
		DesiredPorts: DesiredPorts(cfg, sshPorts),
	}
	if m.Store != nil {
		if settings, err := m.Store.Get(); err == nil {
			status.ManagedPorts = append([]string(nil), settings.UFWManagedPorts...)
		}
	}
	installed, active, err := m.ufwActive(ctx)
	status.Installed = installed
	status.Active = active
	status.Error = err
	return status
}

func (m *Manager) ensureUFW(ctx context.Context) error {
	if m.ufwPath() != "" {
		return nil
	}
	if err := m.installPackages(ctx, "ufw"); err != nil {
		return err
	}
	if m.ufwPath() == "" {
		return fmt.Errorf("ufw не найден после установки")
	}
	return nil
}

// SyncUFW adds the SSH/22 and Xray ports and removes ports that were managed by
// SoloPanel before but are no longer needed. It does not enable UFW.
func (m *Manager) SyncUFW(ctx context.Context, cfg *config.Config) (SyncResult, error) {
	if m.ufwPath() == "" {
		return SyncResult{}, fmt.Errorf("ufw не установлен")
	}
	sshPorts := m.SSHPorts(ctx)
	result, err := m.applyUFWRules(ctx, DesiredPorts(cfg, sshPorts))
	if err != nil {
		return result, err
	}
	result.Active, _, _ = m.ufwActive(ctx)
	return result, nil
}

// SyncUFWIfActive is the automatic hook used after config.json changes. It is
// a no-op unless UFW is installed and active.
func (m *Manager) SyncUFWIfActive(ctx context.Context, cfg *config.Config) (SyncResult, error) {
	installed, active, err := m.ufwActive(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if !installed || !active {
		return SyncResult{}, nil
	}
	sshPorts := m.SSHPorts(ctx)
	result, err := m.applyUFWRules(ctx, DesiredPorts(cfg, sshPorts))
	if err != nil {
		return result, err
	}
	result.Active = true
	return result, nil
}

// EnableUFW installs UFW when needed, allows SSH/Xray ports and enables the
// firewall. Port 22/tcp is always allowed before enabling.
func (m *Manager) EnableUFW(ctx context.Context, cfg *config.Config) (SyncResult, error) {
	if err := m.ensureUFW(ctx); err != nil {
		return SyncResult{}, err
	}
	if output, err := m.ufw(ctx, "default", "deny", "incoming"); err != nil {
		return SyncResult{}, fmt.Errorf("ufw default deny: %w (%s)", err, truncate(output, 600))
	}
	if output, err := m.ufw(ctx, "default", "allow", "outgoing"); err != nil {
		return SyncResult{}, fmt.Errorf("ufw default allow: %w (%s)", err, truncate(output, 600))
	}
	sshPorts := m.SSHPorts(ctx)
	result, err := m.applyUFWRules(ctx, DesiredPorts(cfg, sshPorts))
	if err != nil {
		return result, err
	}
	if output, err := m.ufw(ctx, "--force", "enable"); err != nil {
		return result, fmt.Errorf("ufw enable: %w (%s)", err, truncate(output, 600))
	}
	result.Enabled = true
	result.Active = true
	return result, nil
}

// DisableUFW disables UFW but keeps its rules for the next enable.
func (m *Manager) DisableUFW(ctx context.Context) error {
	if m.ufwPath() == "" {
		return nil
	}
	if output, err := m.ufw(ctx, "--force", "disable"); err != nil {
		return fmt.Errorf("ufw disable: %w (%s)", err, truncate(output, 600))
	}
	return nil
}

func (m *Manager) applyUFWRules(ctx context.Context, desired []string) (SyncResult, error) {
	result := SyncResult{ManagedPorts: append([]string(nil), desired...)}
	previous := []string(nil)
	if m.Store != nil {
		if settings, err := m.Store.Get(); err == nil {
			previous = settings.UFWManagedPorts
		}
	}
	desiredSet := make(map[string]struct{}, len(desired))
	for _, rule := range desired {
		desiredSet[rule] = struct{}{}
	}
	for _, rule := range desired {
		if output, err := m.ufw(ctx, "allow", rule); err != nil {
			return result, fmt.Errorf("ufw allow %s: %w (%s)", rule, err, truncate(output, 600))
		}
		result.Added = append(result.Added, rule)
	}
	for _, rule := range previous {
		if _, keep := desiredSet[rule]; keep {
			continue
		}
		output, err := m.ufw(ctx, "--force", "delete", "allow", rule)
		if err != nil {
			lower := strings.ToLower(output + " " + err.Error())
			if strings.Contains(lower, "could not delete non-existent rule") {
				continue
			}
			return result, fmt.Errorf("ufw delete %s: %w (%s)", rule, err, truncate(output, 600))
		}
		result.Removed = append(result.Removed, rule)
	}
	if m.Store != nil {
		if err := m.Store.Update(func(settings *state.Settings) error {
			settings.UFWManagedPorts = append([]string(nil), desired...)
			return nil
		}); err != nil {
			return result, err
		}
	}
	return result, nil
}
