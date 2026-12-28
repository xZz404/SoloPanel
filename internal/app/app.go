// Package app wires together configuration, Xray, systemd and update logic.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/security"
	"github.com/xZz404/SoloPanel/internal/share"
	"github.com/xZz404/SoloPanel/internal/state"
	"github.com/xZz404/SoloPanel/internal/system"
	"github.com/xZz404/SoloPanel/internal/updater"
	"github.com/xZz404/SoloPanel/internal/version"
	"github.com/xZz404/SoloPanel/internal/xray"
)

const (
	DefaultTarget     = "www.cloudflare.com:443"
	DefaultServerName = "www.cloudflare.com"
)

// Paths contains all filesystem and unit names used by SoloPanel.
type Paths struct {
	ConfigFile    string
	XrayBinary    string
	GeoDir        string
	StateDir      string
	StateFile     string
	ManagerBinary string
	Service       string
	TimerName     string
	UpdateService string
}

// DefaultPaths returns production paths, with environment overrides for
// development and tests.
func DefaultPaths() Paths {
	paths := Paths{
		ConfigFile:    "/usr/local/etc/xray/config.json",
		XrayBinary:    "/usr/local/bin/xray",
		GeoDir:        "/usr/local/share/xray",
		StateDir:      "/var/lib/solopanel",
		ManagerBinary: "/usr/local/bin/spl",
		Service:       "xray",
		TimerName:     "solopanel-geo-update.timer",
		UpdateService: "solopanel-geo-update.service",
	}
	override(&paths.ConfigFile, "SOLOPANEL_CONFIG")
	override(&paths.XrayBinary, "SOLOPANEL_XRAY_BIN")
	override(&paths.GeoDir, "SOLOPANEL_GEO_DIR")
	override(&paths.StateDir, "SOLOPANEL_STATE_DIR")
	override(&paths.ManagerBinary, "SOLOPANEL_MANAGER_BIN")
	override(&paths.Service, "SOLOPANEL_SERVICE")
	override(&paths.TimerName, "SOLOPANEL_TIMER")
	override(&paths.UpdateService, "SOLOPANEL_UPDATE_SERVICE")
	paths.StateFile = filepath.Join(paths.StateDir, "settings.json")
	return paths
}

func override(target *string, env string) {
	if value := strings.TrimSpace(os.Getenv(env)); value != "" {
		*target = value
	}
}

// App is the service layer used by both CLI and TUI.
type App struct {
	Paths    Paths
	Xray     *xray.Client
	System   *system.Manager
	Store    *state.Store
	Updater  *updater.Updater
	HTTP     *http.Client
	Security *security.Manager
}

// New creates an application for paths.
func New(paths Paths) (*App, error) {
	store, err := state.Open(paths.StateFile)
	if err != nil {
		return nil, err
	}
	xrayClient := xray.New(paths.XrayBinary)
	securityManager := security.New(store, paths.Service)
	systemManager := system.New()
	httpClient := &http.Client{Timeout: 10 * time.Minute}
	updaterClient := &updater.Updater{
		HTTP:        httpClient,
		Xray:        xrayClient,
		System:      systemManager,
		XrayPath:    paths.XrayBinary,
		ConfigPath:  paths.ConfigFile,
		GeoDir:      paths.GeoDir,
		ManagerPath: paths.ManagerBinary,
		Service:     paths.Service,
		TimerName:   paths.TimerName,
	}
	return &App{
		Paths:    paths,
		Xray:     xrayClient,
		System:   systemManager,
		Store:    store,
		Security: securityManager,
		Updater:  updaterClient,
		HTTP:     httpClient,
	}, nil
}

// ApplyResult reports a config write and an optional service restart.
type ApplyResult struct {
	Backup      string
	Restarted   bool
	RestartErr  error
	FirewallErr error
}

// LoadConfig reads the current Xray config.
func (a *App) LoadConfig() (*config.Config, error) {
	return config.Load(a.Paths.ConfigFile)
}

// ValidateConfigBytes tests JSON and then asks xray to validate the full
// configuration. The temporary file is created next to config.json so relative
// certificate paths behave the same way.
func (a *App) ValidateConfigBytes(ctx context.Context, data []byte) error {
	if _, err := config.Parse(data); err != nil {
		return err
	}
	dir := filepath.Dir(a.Paths.ConfigFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".solopanel-test-*.json")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := a.Xray.TestConfig(ctx, tempName, a.Paths.GeoDir); err != nil {
		return fmt.Errorf("xray не принял конфигурацию: %w", err)
	}
	return nil
}

// ApplyConfigBytes validates, backs up and atomically replaces config.json.
func (a *App) ApplyConfigBytes(ctx context.Context, data []byte, restart bool) (ApplyResult, error) {
	result := ApplyResult{}
	cfg, err := config.Parse(data)
	if err != nil {
		return result, err
	}
	if err := a.ValidateConfigBytes(ctx, data); err != nil {
		return result, err
	}
	dir := filepath.Dir(a.Paths.ConfigFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return result, err
	}
	if existing, err := os.ReadFile(a.Paths.ConfigFile); err == nil {
		result.Backup = a.Paths.ConfigFile + ".bak"
		if err := atomicWrite(result.Backup, existing, 0o600); err != nil {
			return result, fmt.Errorf("резервная копия config.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	if err := atomicWrite(a.Paths.ConfigFile, data, 0o600); err != nil {
		return result, err
	}
	if a.Security != nil {
		_, result.FirewallErr = a.Security.SyncUFWIfActive(ctx, cfg)
	}
	result.Restarted, result.RestartErr = a.restartIfActive(ctx, restart)
	return result, nil
}

// ApplyConfig serializes and applies a Config.
func (a *App) ApplyConfig(ctx context.Context, cfg *config.Config, restart bool) (ApplyResult, error) {
	data, err := cfg.Bytes()
	if err != nil {
		return ApplyResult{}, err
	}
	return a.ApplyConfigBytes(ctx, data, restart)
}

func (a *App) restartIfActive(ctx context.Context, enabled bool) (bool, error) {
	if !enabled {
		return false, nil
	}
	active, err := a.System.IsActive(ctx, a.Paths.Service)
	if err != nil {
		return false, err
	}
	if !active {
		return false, nil
	}
	if err := a.System.Activate(ctx, "restart", a.Paths.Service); err != nil {
		return false, err
	}
	return true, nil
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".solopanel-write-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

// InitOptions controls creation of the initial VLESS-REALITY config.
type InitOptions struct {
	Port       int
	Host       string
	Target     string
	ServerName string
	Tag        string
	Force      bool
}

// InitResult is returned by Init.
type InitResult struct {
	ConfigPath string
	Host       string
	Port       int
	Tag        string
	Link       string
	PublicKey  string
	LinkError  error
}

// Init creates a working VLESS-REALITY config on a free port when config.json
// is absent (or Force is set).
func (a *App) Init(ctx context.Context, opts InitOptions) (InitResult, error) {
	result := InitResult{ConfigPath: a.Paths.ConfigFile}
	if _, err := os.Stat(a.Paths.ConfigFile); err == nil && !opts.Force {
		return result, fmt.Errorf("конфигурация уже существует: %s (используйте --force)", a.Paths.ConfigFile)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}

	port := opts.Port
	if port == 0 {
		freePort, err := FindFreePort()
		if err != nil {
			return result, err
		}
		port = freePort
	}
	if port < 1 || port > 65535 {
		return result, fmt.Errorf("некорректный порт %d", port)
	}
	target := strings.TrimSpace(opts.Target)
	serverName := strings.TrimSpace(opts.ServerName)
	if target == "" {
		if serverName == "" {
			serverName = DefaultServerName
		}
		target = net.JoinHostPort(serverName, "443")
	}
	if serverName == "" {
		host, _, err := net.SplitHostPort(target)
		if err != nil {
			return result, fmt.Errorf("target должен иметь вид host:port: %q", target)
		}
		serverName = host
	}
	tag := strings.TrimSpace(opts.Tag)
	if tag == "" {
		tag = "vless-reality"
	}
	uuid, err := a.Xray.UUID(ctx)
	if err != nil {
		return result, err
	}
	keys, err := a.Xray.X25519(ctx)
	if err != nil {
		return result, err
	}
	shortID, err := xray.ShortID()
	if err != nil {
		return result, err
	}
	node, err := config.BuildPreset(config.KindInbound, "vless-reality-vision", config.Options{
		Tag:        tag,
		Listen:     "0.0.0.0",
		Port:       port,
		Target:     target,
		ServerName: serverName,
		UUID:       uuid,
		PrivateKey: keys.Private,
		ShortID:    shortID,
	})
	if err != nil {
		return result, err
	}
	direct, err := config.BuildPreset(config.KindOutbound, "freedom", config.Options{Tag: "direct"})
	if err != nil {
		return result, err
	}
	block, err := config.BuildPreset(config.KindOutbound, "blackhole", config.Options{Tag: "block"})
	if err != nil {
		return result, err
	}
	cfg := &config.Config{
		Inbounds:  []config.Node{node},
		Outbounds: []config.Node{direct, block},
		Routing: &config.Routing{
			DomainStrategy: "AsIs",
			Rules: []map[string]any{
				{
					"type":        "field",
					"ip":          []any{"geoip:private"},
					"outboundTag": "direct",
				},
			},
		},
		Log: json.RawMessage(`{"loglevel":"warning"}`),
	}
	if _, err := a.ApplyConfig(ctx, cfg, false); err != nil {
		return result, err
	}

	host := strings.TrimSpace(opts.Host)
	if host == "" {
		if settings, err := a.Store.Get(); err == nil {
			host = settings.PublicHost
		}
	}
	if host == "" {
		if detected, err := a.DetectPublicIP(ctx); err == nil {
			host = detected
			_ = a.Store.Update(func(settings *state.Settings) error {
				settings.PublicHost = detected
				return nil
			})
		}
	}
	if host != "" {
		_ = a.Store.Update(func(settings *state.Settings) error {
			settings.PublicHost = host
			return nil
		})
	}
	result.Host = host
	result.Port = port
	result.Tag = tag
	result.PublicKey = keys.Public
	if host == "" {
		result.LinkError = fmt.Errorf("не удалось определить публичный адрес; укажите его через --host")
		return result, nil
	}
	link, err := share.Link(node, share.Options{Host: host, PublicKey: keys.Public})
	if err != nil {
		result.LinkError = err
		return result, nil
	}
	result.Link = link
	return result, nil
}

// FindFreePort asks the kernel for a free TCP port.
func FindFreePort() (int, error) {
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return 0, fmt.Errorf("поиск свободного порта: %w", err)
	}
	defer listener.Close()
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("неожиданный тип адреса %T", listener.Addr())
	}
	return address.Port, nil
}

// PresetInput is supplied by the TUI constructor and CLI helpers.
type PresetInput struct {
	Tag        string
	Listen     string
	Port       int
	Target     string
	ServerName string
	Path       string
	CertFile   string
	KeyFile    string
	Method     string
}

// CreateNode generates credentials and builds a preset node. It does not save
// it; the caller adds it to Config and applies the config.
func (a *App) CreateNode(ctx context.Context, kind, presetID string, input PresetInput) (config.Node, error) {
	cfg, err := config.Load(a.Paths.ConfigFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg = &config.Config{}
		} else {
			return config.Node{}, err
		}
	}
	baseTag := strings.TrimSpace(input.Tag)
	if baseTag == "" {
		baseTag = defaultTag(presetID)
	}
	tag := cfg.UniqueTag(baseTag)
	opts := config.Options{
		Tag:        tag,
		Listen:     strings.TrimSpace(input.Listen),
		Port:       input.Port,
		Target:     strings.TrimSpace(input.Target),
		ServerName: strings.TrimSpace(input.ServerName),
		Path:       strings.TrimSpace(input.Path),
		CertFile:   strings.TrimSpace(input.CertFile),
		KeyFile:    strings.TrimSpace(input.KeyFile),
		Method:     strings.TrimSpace(input.Method),
	}
	if kind == config.KindOutbound {
		return config.BuildPreset(kind, presetID, opts)
	}
	if opts.Port == 0 {
		opts.Port = 443
	}
	if presetID == "vless-reality-vision" || presetID == "vless-xhttp-reality" {
		if opts.Target == "" {
			if opts.ServerName != "" {
				opts.Target = net.JoinHostPort(opts.ServerName, "443")
			} else {
				opts.Target = DefaultTarget
				opts.ServerName = DefaultServerName
			}
		}
		if opts.ServerName == "" {
			host, _, err := net.SplitHostPort(opts.Target)
			if err != nil {
				return config.Node{}, fmt.Errorf("target должен иметь вид host:port: %q", opts.Target)
			}
			opts.ServerName = host
		}
	}
	switch presetID {
	case "vless-reality-vision", "vless-xhttp-reality", "vless-ws-tls":
		id, err := a.Xray.UUID(ctx)
		if err != nil {
			return config.Node{}, err
		}
		opts.UUID = id
	case "shadowsocks-2022":
		if opts.Method == "" {
			opts.Method = "2022-blake3-aes-256-gcm"
		}
		password, err := xray.ShadowsocksKey(opts.Method)
		if err != nil {
			return config.Node{}, err
		}
		opts.Password = password
	}
	if presetID == "vless-reality-vision" || presetID == "vless-xhttp-reality" {
		keys, err := a.Xray.X25519(ctx)
		if err != nil {
			return config.Node{}, err
		}
		shortID, err := xray.ShortID()
		if err != nil {
			return config.Node{}, err
		}
		opts.PrivateKey = keys.Private
		opts.ShortID = shortID
	}
	return config.BuildPreset(kind, presetID, opts)
}

func defaultTag(presetID string) string {
	switch presetID {
	case "vless-reality-vision":
		return "vless-reality"
	case "vless-xhttp-reality":
		return "vless-xhttp"
	case "vless-ws-tls":
		return "vless-ws"
	case "shadowsocks-2022":
		return "ss2022"
	case "freedom":
		return "direct"
	case "blackhole":
		return "block"
	default:
		return "node"
	}
}

// ReplaceInbound replaces an inbound by index and updates inboundTag references
// if the tag changed.
func (a *App) ReplaceInbound(ctx context.Context, index int, node config.Node, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if index < 0 || index >= len(cfg.Inbounds) {
		return ApplyResult{}, fmt.Errorf("inbound %d не найден", index)
	}
	if strings.TrimSpace(node.Tag) == "" {
		return ApplyResult{}, fmt.Errorf("тег inbound обязателен")
	}
	for i := range cfg.Inbounds {
		if i != index && cfg.Inbounds[i].Tag == node.Tag {
			return ApplyResult{}, fmt.Errorf("inbound с тегом %q уже существует", node.Tag)
		}
	}
	oldTag := cfg.Inbounds[index].Tag
	cfg.Inbounds[index] = node
	if oldTag != node.Tag {
		renameRoutingReference(cfg, "inboundTag", oldTag, node.Tag)
	}
	return a.ApplyConfig(ctx, cfg, restart)
}

// ReplaceOutbound replaces an outbound by index and updates outboundTag
// references if the tag changed.
func (a *App) ReplaceOutbound(ctx context.Context, index int, node config.Node, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if index < 0 || index >= len(cfg.Outbounds) {
		return ApplyResult{}, fmt.Errorf("outbound %d не найден", index)
	}
	if strings.TrimSpace(node.Tag) == "" {
		return ApplyResult{}, fmt.Errorf("тег outbound обязателен")
	}
	for i := range cfg.Outbounds {
		if i != index && cfg.Outbounds[i].Tag == node.Tag {
			return ApplyResult{}, fmt.Errorf("outbound с тегом %q уже существует", node.Tag)
		}
	}
	oldTag := cfg.Outbounds[index].Tag
	cfg.Outbounds[index] = node
	if oldTag != node.Tag {
		renameRoutingReference(cfg, "outboundTag", oldTag, node.Tag)
	}
	return a.ApplyConfig(ctx, cfg, restart)
}

// AddRule appends a routing rule and applies the config.
func (a *App) AddRule(ctx context.Context, outboundTag string, domains, ips []string, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if _, outbound := cfg.FindOutbound(strings.TrimSpace(outboundTag)); outbound == nil {
		return ApplyResult{}, fmt.Errorf("outbound %q не найден", outboundTag)
	}
	routing := cfg.EnsureRouting()
	domainList := splitList(domains)
	ipList := splitList(ips)
	if err := routing.AddRule(outboundTag, domainList, ipList); err != nil {
		return ApplyResult{}, err
	}
	return a.ApplyConfig(ctx, cfg, restart)
}

// DeleteRule removes a routing rule by index and applies the config.
func (a *App) DeleteRule(ctx context.Context, index int, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if cfg.Routing == nil {
		return ApplyResult{}, fmt.Errorf("секция routing отсутствует")
	}
	if err := cfg.Routing.DeleteRule(index); err != nil {
		return ApplyResult{}, err
	}
	return a.ApplyConfig(ctx, cfg, restart)
}

func splitList(values []string) []string {
	var result []string
	for _, value := range values {
		result = append(result, strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
		})...)
	}
	return result
}

func renameRoutingReference(cfg *config.Config, field, oldTag, newTag string) {
	if cfg.Routing == nil {
		return
	}
	for _, rule := range cfg.Routing.Rules {
		value, ok := rule[field]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == oldTag {
				rule[field] = newTag
			}
		case []any:
			for i, item := range typed {
				if text, ok := item.(string); ok && text == oldTag {
					typed[i] = newTag
				}
			}
		case []string:
			for i, text := range typed {
				if text == oldTag {
					typed[i] = newTag
				}
			}
		}
	}
}

// Link builds a client link for an inbound. Host falls back to settings or
// public-IP detection. REALITY public keys are derived from the private key.
func (a *App) Link(ctx context.Context, node config.Node, host string) (string, error) {
	if strings.TrimSpace(host) == "" {
		resolved, err := a.ResolveHost(ctx)
		if err != nil {
			return "", err
		}
		host = resolved
	}
	publicKey := ""
	if node.Security() == "reality" {
		reality := config.NestedMap(node.StreamSettings, "realitySettings")
		if reality == nil {
			return "", fmt.Errorf("у inbound нет realitySettings")
		}
		privateKey, _ := reality["privateKey"].(string)
		if privateKey == "" {
			return "", fmt.Errorf("у REALITY inbound нет privateKey")
		}
		derived, err := a.Xray.PublicKey(ctx, privateKey)
		if err != nil {
			return "", err
		}
		publicKey = derived
	}
	return share.Link(node, share.Options{Host: host, PublicKey: publicKey})
}

// LinkForTag finds an inbound and builds its client link. An empty tag selects
// the first linkable inbound.
func (a *App) LinkForTag(ctx context.Context, tag, host string) (string, config.Node, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return "", config.Node{}, err
	}
	var selected *config.Node
	if strings.TrimSpace(tag) != "" {
		_, selected = cfg.FindInbound(strings.TrimSpace(tag))
		if selected == nil {
			return "", config.Node{}, fmt.Errorf("inbound %q не найден", tag)
		}
	} else {
		for i := range cfg.Inbounds {
			if cfg.Inbounds[i].Protocol == "vless" || cfg.Inbounds[i].Protocol == "shadowsocks" {
				selected = &cfg.Inbounds[i]
				break
			}
		}
		if selected == nil {
			return "", config.Node{}, fmt.Errorf("нет inbound, для которого можно построить ссылку")
		}
	}
	link, err := a.Link(ctx, *selected, host)
	if err != nil {
		return "", config.Node{}, err
	}
	return link, *selected, nil
}

// ResolveHost returns host, the configured public host, or a detected IP.
func (a *App) ResolveHost(ctx context.Context) (string, error) {
	settings, err := a.Store.Get()
	if err != nil {
		return "", err
	}
	if host := strings.TrimSpace(settings.PublicHost); host != "" {
		return host, nil
	}
	detected, err := a.DetectPublicIP(ctx)
	if err != nil {
		return "", fmt.Errorf("публичный адрес не задан: %w", err)
	}
	_ = a.Store.Update(func(settings *state.Settings) error {
		settings.PublicHost = detected
		return nil
	})
	return detected, nil
}

// DetectPublicIP tries several public IP echo services.
func (a *App) DetectPublicIP(ctx context.Context) (string, error) {
	endpoints := []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://icanhazip.com",
		"https://api6.ipify.org",
	}
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	var lastErr error
	for _, endpoint := range endpoints {
		requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		request.Header.Set("User-Agent", "SoloPanel")
		response, err := client.Do(request)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 128))
		response.Body.Close()
		cancel()
		if readErr != nil || response.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s: HTTP %d", endpoint, response.StatusCode)
			continue
		}
		value := strings.TrimSpace(string(body))
		if net.ParseIP(value) != nil {
			return value, nil
		}
		lastErr = fmt.Errorf("%s вернул не IP: %q", endpoint, value)
	}
	if lastErr == nil {
		lastErr = errors.New("нет доступных сервисов")
	}
	return "", lastErr
}

// PublicHost returns the host configured in settings, if any.
func (a *App) PublicHost() (string, error) {
	settings, err := a.Store.Get()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(settings.PublicHost), nil
}

// Repository returns the GitHub repository used for self-updates.
func (a *App) Repository() string {
	if settings, err := a.Store.Get(); err == nil && strings.TrimSpace(settings.Repository) != "" {
		return strings.TrimSpace(settings.Repository)
	}
	if strings.TrimSpace(version.Repository) != "" {
		return strings.TrimSpace(version.Repository)
	}
	return "xZz404/SoloPanel"
}

// CurrentVersion returns the installed Xray version.
func (a *App) CurrentVersion(ctx context.Context) (string, error) {
	return a.Xray.Version(ctx)
}
