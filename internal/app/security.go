package app

import (
	"context"

	"github.com/xZz404/SoloPanel/internal/security"
)

// SecurityStatus returns UFW/fail2ban state and the ports currently required by
// config.json.
func (a *App) SecurityStatus(ctx context.Context) security.Status {
	cfg, _ := a.LoadConfig()
	return a.Security.Status(ctx, cfg)
}

// EnableUFW installs UFW when missing, allows SSH and Xray ports and enables it.
func (a *App) EnableUFW(ctx context.Context) (security.SyncResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return security.SyncResult{}, err
	}
	return a.Security.EnableUFW(ctx, cfg)
}

// DisableUFW disables UFW but keeps its rules.
func (a *App) DisableUFW(ctx context.Context) error {
	return a.Security.DisableUFW(ctx)
}

// SyncUFW updates firewall rules for the current config without enabling UFW.
func (a *App) SyncUFW(ctx context.Context) (security.SyncResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return security.SyncResult{}, err
	}
	return a.Security.SyncUFW(ctx, cfg)
}

// EnableFail2ban installs/writes jails and enables fail2ban.
func (a *App) EnableFail2ban(ctx context.Context) error {
	return a.Security.EnableFail2ban(ctx)
}

// DisableFail2ban disables fail2ban but keeps its configuration.
func (a *App) DisableFail2ban(ctx context.Context) error {
	return a.Security.DisableFail2ban(ctx)
}
