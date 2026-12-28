package app

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/share"
	"github.com/xZz404/SoloPanel/internal/state"
	"github.com/xZz404/SoloPanel/internal/system"
	"github.com/xZz404/SoloPanel/internal/updater"
	"github.com/xZz404/SoloPanel/internal/version"
)

// RuntimeStatus is a dashboard/CLI snapshot.
type RuntimeStatus struct {
	Service      system.Status
	ServiceErr   error
	Version      string
	VersionErr   error
	GeoIPTime    time.Time
	GeoIPErr     error
	GeoSiteTime  time.Time
	GeoSiteErr   error
	ConfigExists bool
	TimerActive  bool
	TimerEnabled bool
	TimerErr     error
}

// Status gathers service, core version, geo database and timer information.
func (a *App) Status(ctx context.Context) RuntimeStatus {
	status := RuntimeStatus{}
	status.Service, status.ServiceErr = a.System.ServiceStatus(ctx, a.Paths.Service)
	status.Version, status.VersionErr = a.Xray.Version(ctx)
	status.GeoIPTime, status.GeoIPErr = fileModTime(a.Paths.GeoDir + "/geoip.dat")
	status.GeoSiteTime, status.GeoSiteErr = fileModTime(a.Paths.GeoDir + "/geosite.dat")
	if _, err := os.Stat(a.Paths.ConfigFile); err == nil {
		status.ConfigExists = true
	}
	status.TimerActive, status.TimerEnabled, status.TimerErr = a.System.TimerStatus(ctx, a.Paths.TimerName)
	return status
}

func fileModTime(path string) (time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// ServiceAction performs start, stop or restart on the xray unit.
func (a *App) ServiceAction(ctx context.Context, action string) error {
	return a.System.Activate(ctx, action, a.Paths.Service)
}

// TestCurrentConfig validates the live config with the installed binary.
func (a *App) TestCurrentConfig(ctx context.Context) error {
	return a.Xray.TestConfig(ctx, a.Paths.ConfigFile, a.Paths.GeoDir)
}

// SetTimer toggles the weekly geo-update timer.
func (a *App) SetTimer(ctx context.Context, enable bool) error {
	return a.System.SetTimer(ctx, a.Paths.TimerName, enable)
}

// GeoSource resolves the configured geo database source.
func (a *App) GeoSource() (updater.GeoSource, error) {
	settings, err := a.Store.Get()
	if err != nil {
		return updater.GeoSource{}, err
	}
	return updater.ResolveGeoSource(settings.GeoSource, settings.GeoIPURL, settings.GeoSiteURL)
}

// UpdateCore updates Xray-core and optionally restarts the service.
func (a *App) UpdateCore(ctx context.Context, restart bool, progress func(string)) (updater.CoreResult, error) {
	currentVersion, err := a.CurrentVersion(ctx)
	if err != nil {
		currentVersion = ""
	}
	if progress != nil {
		progress("Текущая версия xray: " + valueOr(currentVersion, "неизвестна"))
	}
	return a.Updater.UpdateCore(ctx, currentVersion, restart, progress)
}

// UpdateGeo updates geo databases and optionally restarts the service.
func (a *App) UpdateGeo(ctx context.Context, restart bool, progress func(string)) (updater.GeoResult, error) {
	source, err := a.GeoSource()
	if err != nil {
		return updater.GeoResult{}, err
	}
	if progress != nil {
		progress("Источник geo-баз: " + source.Name)
	}
	return a.Updater.UpdateGeo(ctx, source, restart, progress)
}

// UpdateSelf updates the spl binary. A manual restart of spl is needed.
func (a *App) UpdateSelf(ctx context.Context, force bool, progress func(string)) (updater.SelfResult, error) {
	return a.Updater.UpdateSelf(ctx, a.Repository(), version.Version, force, progress)
}

// SaveSettings persists manager settings.
func (a *App) SaveSettings(settings state.Settings) error {
	return a.Store.Update(func(current *state.Settings) error {
		*current = settings
		return nil
	})
}

// GetSettings returns manager settings.
func (a *App) GetSettings() (state.Settings, error) {
	return a.Store.Get()
}

// RenderQR renders a link into terminal QR blocks.
func RenderQR(link string) (string, error) {
	return share.RenderQR(link)
}

// NodeJSON pretty-prints a node.
func NodeJSON(node config.Node) ([]byte, error) {
	data, err := json.MarshalIndent(node, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
