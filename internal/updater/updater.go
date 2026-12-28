// Package updater downloads, verifies and installs Xray-core, geo databases and
// SoloPanel itself.
package updater

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xZz404/SoloPanel/internal/system"
	"github.com/xZz404/SoloPanel/internal/xray"
)

const (
	loyalGeoIP   = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
	loyalGeoSite = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat"
	v2flyGeoIP   = "https://github.com/v2fly/geoip/releases/latest/download/geoip.dat"
	v2flyGeoSite = "https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat"
)

// GeoSource holds the two download URLs for a geo database update.
type GeoSource struct {
	Name       string
	GeoIPURL   string
	GeoSiteURL string
}

// ResolveGeoSource selects a known source or validates custom URLs.
func ResolveGeoSource(name, customIP, customSite string) (GeoSource, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = "loyalsoldier"
	}
	switch name {
	case "loyalsoldier":
		return GeoSource{Name: name, GeoIPURL: loyalGeoIP, GeoSiteURL: loyalGeoSite}, nil
	case "v2fly":
		return GeoSource{Name: name, GeoIPURL: v2flyGeoIP, GeoSiteURL: v2flyGeoSite}, nil
	case "custom":
		customIP = strings.TrimSpace(customIP)
		customSite = strings.TrimSpace(customSite)
		if customIP == "" || customSite == "" {
			return GeoSource{}, fmt.Errorf("для custom-источника нужны оба URL: geoip и geosite")
		}
		if err := validateHTTPURL(customIP); err != nil {
			return GeoSource{}, fmt.Errorf("geoip URL: %w", err)
		}
		if err := validateHTTPURL(customSite); err != nil {
			return GeoSource{}, fmt.Errorf("geosite URL: %w", err)
		}
		return GeoSource{Name: name, GeoIPURL: customIP, GeoSiteURL: customSite}, nil
	default:
		return GeoSource{}, fmt.Errorf("неизвестный источник geo-баз %q", name)
	}
}

func validateHTTPURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("ожидается http(s)-URL")
	}
	if parsed.Host == "" {
		return fmt.Errorf("URL без хоста")
	}
	return nil
}

// Updater performs update operations.
type Updater struct {
	HTTP        *http.Client
	APIBase     string
	Xray        *xray.Client
	System      *system.Manager
	XrayPath    string
	ConfigPath  string
	GeoDir      string
	ManagerPath string
	Service     string
	TimerName   string
	Arch        string // empty means runtime.GOARCH
}

// CoreResult describes an update-core operation.
type CoreResult struct {
	Previous   string
	Version    string
	Updated    bool
	Restarted  bool
	RestartErr error
}

// GeoResult describes an update-geo operation.
type GeoResult struct {
	Source       string
	GeoIPURL     string
	GeoSiteURL   string
	GeoIPBytes   int64
	GeoSiteBytes int64
	Restarted    bool
	RestartErr   error
}

// SelfResult describes an update-self operation.
type SelfResult struct {
	Previous string
	Version  string
	Path     string
	Updated  bool
}

// CoreAssetForArch maps a Go architecture to the official Xray archive name.
func CoreAssetForArch(arch string) (string, error) {
	switch arch {
	case "amd64":
		return "Xray-linux-64.zip", nil
	case "arm64":
		return "Xray-linux-arm64-v8a.zip", nil
	default:
		return "", fmt.Errorf("архитектура %s не поддерживается (нужны amd64 или arm64)", arch)
	}
}

func (u *Updater) arch() string {
	if u.Arch != "" {
		return u.Arch
	}
	return runtime.GOARCH
}

func (u *Updater) service() string {
	if u.Service != "" {
		return u.Service
	}
	return "xray"
}

func (u *Updater) xrayClient() *xray.Client {
	if u.Xray != nil {
		return u.Xray
	}
	return xray.New(u.XrayPath)
}

func (u *Updater) restartIfNeeded(ctx context.Context, restart bool, progress func(string)) (bool, error) {
	if !restart || u.System == nil {
		return false, nil
	}
	active, err := u.System.IsActive(ctx, u.service())
	if err != nil {
		return false, err
	}
	if !active {
		return false, nil
	}
	if progress != nil {
		progress("Перезапуск xray…")
	}
	if err := u.System.Activate(ctx, "restart", u.service()); err != nil {
		return false, err
	}
	return true, nil
}

// UpdateCore downloads the latest Xray release, verifies it, tests the current
// config with the new binary and only then replaces /usr/local/bin/xray.
func (u *Updater) UpdateCore(ctx context.Context, currentVersion string, restart bool, progress func(string)) (CoreResult, error) {
	result := CoreResult{Previous: strings.TrimPrefix(currentVersion, "v")}
	notify := func(message string) {
		if progress != nil {
			progress(message)
		}
	}
	notify("Получение информации о последнем релизе Xray-core…")
	release, err := u.LatestRelease(ctx, "XTLS/Xray-core")
	if err != nil {
		return result, err
	}
	result.Version = strings.TrimPrefix(release.TagName, "v")
	if result.Previous != "" && result.Previous == result.Version {
		return result, nil
	}
	assetName, err := CoreAssetForArch(u.arch())
	if err != nil {
		return result, err
	}
	asset := release.AssetByName(assetName)
	if asset == nil {
		return result, fmt.Errorf("в релизе %s нет файла %s", release.TagName, assetName)
	}
	checksumAsset := release.AssetByName(assetName + ".dgst")
	if checksumAsset == nil {
		return result, fmt.Errorf("в релизе %s нет контрольной суммы %s.dgst", release.TagName, assetName)
	}
	tempDir, err := os.MkdirTemp("", "solopanel-core-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)

	notify("Скачивание Xray-core " + result.Version + "…")
	zipPath := filepath.Join(tempDir, assetName)
	if _, err := u.DownloadTo(ctx, asset.DownloadURL, zipPath, 256*1024*1024); err != nil {
		return result, err
	}
	checksumData, err := u.DownloadBytes(ctx, checksumAsset.DownloadURL, 1<<20)
	if err != nil {
		return result, err
	}
	checksums, err := ParseDGST(checksumData)
	if err != nil {
		return result, err
	}
	expected := checksums["SHA2-256"]
	if expected == "" {
		return result, fmt.Errorf("в %s отсутствует SHA2-256", checksumAsset.Name)
	}
	notify("Проверка SHA-256…")
	if err := verifySHA256(zipPath, expected); err != nil {
		return result, err
	}
	newBinary, err := extractFile(zipPath, "xray", tempDir)
	if err != nil {
		return result, err
	}
	if _, err := xray.VersionWithBinary(ctx, newBinary); err != nil {
		return result, fmt.Errorf("новый бинарник xray не запускается: %w", err)
	}
	notify("Проверка текущего config.json новым xray…")
	if err := xray.TestConfigWithBinary(ctx, newBinary, u.ConfigPath, u.GeoDir); err != nil {
		return result, fmt.Errorf("новое ядро не приняло текущую конфигурацию: %w", err)
	}
	notify("Установка новой версии xray…")
	if err := replaceFile(u.XrayPath, newBinary, 0o755); err != nil {
		return result, err
	}
	result.Updated = true
	result.Restarted, result.RestartErr = u.restartIfNeeded(ctx, restart, progress)
	return result, nil
}

// UpdateGeo downloads both databases to a staging directory, validates the
// current config with those files, and only then installs them.
func (u *Updater) UpdateGeo(ctx context.Context, source GeoSource, restart bool, progress func(string)) (GeoResult, error) {
	result := GeoResult{Source: source.Name, GeoIPURL: source.GeoIPURL, GeoSiteURL: source.GeoSiteURL}
	notify := func(message string) {
		if progress != nil {
			progress(message)
		}
	}
	if source.GeoIPURL == "" || source.GeoSiteURL == "" {
		return result, fmt.Errorf("не заданы URL geo-баз")
	}
	tempDir, err := os.MkdirTemp("", "solopanel-geo-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)

	geoIPPath := filepath.Join(tempDir, "geoip.dat")
	geoSitePath := filepath.Join(tempDir, "geosite.dat")
	notify("Скачивание geoip.dat…")
	if result.GeoIPBytes, err = u.DownloadTo(ctx, source.GeoIPURL, geoIPPath, 256*1024*1024); err != nil {
		return result, err
	}
	notify("Скачивание geosite.dat…")
	if result.GeoSiteBytes, err = u.DownloadTo(ctx, source.GeoSiteURL, geoSitePath, 256*1024*1024); err != nil {
		return result, err
	}
	if result.GeoIPBytes < 1024 || result.GeoSiteBytes < 1024 {
		return result, fmt.Errorf("скачанные geo-файлы слишком малы; проверьте URL источника")
	}
	notify("Проверка config.json с новыми geo-базами…")
	if err := xray.TestConfigWithBinary(ctx, u.xrayClient().Bin, u.ConfigPath, tempDir); err != nil {
		return result, fmt.Errorf("конфигурация не прошла проверку с новыми geo-базами: %w", err)
	}
	if err := os.MkdirAll(u.GeoDir, 0o755); err != nil {
		return result, err
	}
	notify("Установка geoip.dat…")
	if err := replaceFile(filepath.Join(u.GeoDir, "geoip.dat"), geoIPPath, 0o644); err != nil {
		return result, err
	}
	notify("Установка geosite.dat…")
	if err := replaceFile(filepath.Join(u.GeoDir, "geosite.dat"), geoSitePath, 0o644); err != nil {
		return result, err
	}
	result.Restarted, result.RestartErr = u.restartIfNeeded(ctx, restart, progress)
	return result, nil
}

// SelfAssetForArch returns the release asset name for SoloPanel.
func SelfAssetForArch(arch string) (string, error) {
	switch arch {
	case "amd64", "arm64":
		return "spl-linux-" + arch, nil
	default:
		return "", fmt.Errorf("архитектура %s не поддерживается (нужны amd64 или arm64)", arch)
	}
}

// UpdateSelf replaces the running SoloPanel binary. A restart of spl is
// required after a successful update.
func (u *Updater) UpdateSelf(ctx context.Context, repo, currentVersion string, force bool, progress func(string)) (SelfResult, error) {
	result := SelfResult{Previous: currentVersion, Path: u.ManagerPath}
	notify := func(message string) {
		if progress != nil {
			progress(message)
		}
	}
	if strings.TrimSpace(repo) == "" {
		return result, fmt.Errorf("не задан GitHub-репозиторий")
	}
	notify("Получение информации о релизе SoloPanel…")
	release, err := u.LatestRelease(ctx, repo)
	if err != nil {
		return result, err
	}
	result.Version = release.TagName
	if !force && currentVersion != "" && currentVersion != "dev" && strings.TrimPrefix(currentVersion, "v") == strings.TrimPrefix(release.TagName, "v") {
		return result, nil
	}
	assetName, err := SelfAssetForArch(u.arch())
	if err != nil {
		return result, err
	}
	asset := release.AssetByName(assetName)
	if asset == nil {
		return result, fmt.Errorf("в релизе %s нет файла %s", release.TagName, assetName)
	}
	checksumAsset := release.AssetByName("spl-checksums.txt")
	if checksumAsset == nil {
		return result, fmt.Errorf("в релизе %s нет файла spl-checksums.txt", release.TagName)
	}
	checksumsData, err := u.DownloadBytes(ctx, checksumAsset.DownloadURL, 1<<20)
	if err != nil {
		return result, err
	}
	checksums := ParseChecksums(checksumsData)
	expected := checksums[assetName]
	if expected == "" {
		return result, fmt.Errorf("в spl-checksums.txt нет суммы для %s", assetName)
	}
	tempDir, err := os.MkdirTemp("", "solopanel-self-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)
	newBinary := filepath.Join(tempDir, "spl")
	notify("Скачивание SoloPanel " + result.Version + "…")
	if _, err := u.DownloadTo(ctx, asset.DownloadURL, newBinary, 256*1024*1024); err != nil {
		return result, err
	}
	if err := verifySHA256(newBinary, expected); err != nil {
		return result, err
	}
	notify("Установка нового spl…")
	if err := replaceFile(u.ManagerPath, newBinary, 0o755); err != nil {
		return result, err
	}
	result.Updated = true
	return result, nil
}
