package config

import (
	"fmt"
	"strings"
)

const (
	KindInbound  = "inbound"
	KindOutbound = "outbound"
)

// Preset describes a one-click node template.
type Preset struct {
	ID          string
	Kind        string
	Title       string
	Description string
}

// InboundPresets are the supported server-side templates.
var InboundPresets = []Preset{
	{
		ID:          "vless-reality-vision",
		Kind:        KindInbound,
		Title:       "VLESS + REALITY + XTLS-Vision",
		Description: "TCP inbound с REALITY и flow xtls-rprx-vision. Рекомендуемый вариант.",
	},
	{
		ID:          "vless-xhttp-reality",
		Kind:        KindInbound,
		Title:       "VLESS + XHTTP + REALITY",
		Description: "XHTTP (SplitHTTP) транспорт с REALITY, современная замена WS/HTTPUpgrade.",
	},
	{
		ID:          "vless-ws-tls",
		Kind:        KindInbound,
		Title:       "VLESS + WebSocket + TLS",
		Description: "Классический WS inbound с собственным сертификатом.",
	},
	{
		ID:          "shadowsocks-2022",
		Kind:        KindInbound,
		Title:       "Shadowsocks 2022",
		Description: "AEAD-2022 inbound с ключом, сгенерированным случайно.",
	},
}

// OutboundPresets are the supported client-side templates.
var OutboundPresets = []Preset{
	{
		ID:          "freedom",
		Kind:        KindOutbound,
		Title:       "Freedom (direct)",
		Description: "Прямой выход в интернет. Обычно используется для тега direct.",
	},
	{
		ID:          "blackhole",
		Kind:        KindOutbound,
		Title:       "Blackhole (block)",
		Description: "Отбрасывает трафик. Обычно используется для тега block.",
	},
}

// LookupPreset finds a preset by kind and ID.
func LookupPreset(kind, id string) (Preset, error) {
	var source []Preset
	switch kind {
	case KindInbound:
		source = InboundPresets
	case KindOutbound:
		source = OutboundPresets
	default:
		return Preset{}, fmt.Errorf("неизвестный тип узла %q", kind)
	}
	for _, preset := range source {
		if preset.ID == id {
			return preset, nil
		}
	}
	return Preset{}, fmt.Errorf("пресет %q не найден", id)
}

// Options contains all values that a preset may need. Callers generate
// credentials and pass them in; BuildPreset itself performs no I/O.
type Options struct {
	Tag        string
	Listen     string
	Port       int
	Target     string
	ServerName string
	Path       string
	CertFile   string
	KeyFile    string
	UUID       string
	Flow       string
	PrivateKey string
	ShortID    string
	Method     string
	Password   string
}

// BuildPreset builds a complete inbound or outbound entry.
func BuildPreset(kind, id string, opts Options) (Node, error) {
	if _, err := LookupPreset(kind, id); err != nil {
		return Node{}, err
	}
	opts.Tag = strings.TrimSpace(opts.Tag)
	if opts.Tag == "" {
		return Node{}, fmt.Errorf("тег узла обязателен")
	}
	if kind == KindOutbound {
		return buildOutbound(id, opts)
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return Node{}, fmt.Errorf("порт должен быть в диапазоне 1..65535")
	}
	if opts.Listen == "" {
		opts.Listen = "0.0.0.0"
	}
	switch id {
	case "vless-reality-vision":
		return buildVLESSRealityVision(opts)
	case "vless-xhttp-reality":
		return buildVLESSXHTTPReality(opts)
	case "vless-ws-tls":
		return buildVLESSWSTLS(opts)
	case "shadowsocks-2022":
		return buildShadowsocks2022(opts)
	default:
		return Node{}, fmt.Errorf("пресет %q не реализован", id)
	}
}

func buildOutbound(id string, opts Options) (Node, error) {
	node := Node{Tag: opts.Tag}
	switch id {
	case "freedom":
		node.Protocol = "freedom"
		node.Settings = map[string]any{"domainStrategy": "AsIs"}
	case "blackhole":
		node.Protocol = "blackhole"
		node.Settings = map[string]any{}
	default:
		return Node{}, fmt.Errorf("outbound-пресет %q не реализован", id)
	}
	return node, nil
}

func buildVLESSRealityVision(opts Options) (Node, error) {
	if err := requireReality(opts); err != nil {
		return Node{}, err
	}
	if opts.UUID == "" {
		return Node{}, fmt.Errorf("UUID обязателен")
	}
	flow := opts.Flow
	if flow == "" {
		flow = "xtls-rprx-vision"
	}
	return newRealityInbound(opts, "tcp", flow, nil), nil
}

func buildVLESSXHTTPReality(opts Options) (Node, error) {
	if err := requireReality(opts); err != nil {
		return Node{}, err
	}
	if opts.UUID == "" {
		return Node{}, fmt.Errorf("UUID обязателен")
	}
	if opts.Path == "" {
		opts.Path = "/solopanel-xhttp"
	}
	if !strings.HasPrefix(opts.Path, "/") {
		opts.Path = "/" + opts.Path
	}
	extra := map[string]any{
		"xhttpSettings": map[string]any{
			"path": opts.Path,
			"mode": "auto",
		},
	}
	return newRealityInbound(opts, "xhttp", "", extra), nil
}

func newRealityInbound(opts Options, network, flow string, streamExtra map[string]any) Node {
	stream := map[string]any{
		"network":  network,
		"security": "reality",
		"realitySettings": map[string]any{
			"show":        false,
			"target":      opts.Target,
			"serverNames": []any{opts.ServerName},
			"privateKey":  opts.PrivateKey,
			"shortIds":    []any{opts.ShortID},
		},
	}
	for key, value := range streamExtra {
		stream[key] = value
	}
	return Node{
		Tag:      opts.Tag,
		Listen:   opts.Listen,
		Port:     opts.Port,
		Protocol: "vless",
		Settings: map[string]any{
			"clients": []any{
				map[string]any{
					"id":   opts.UUID,
					"flow": flow,
				},
			},
			"decryption": "none",
		},
		StreamSettings: stream,
		Sniffing: map[string]any{
			"enabled":      true,
			"destOverride": []any{"http", "tls", "quic"},
			"routeOnly":    true,
		},
	}
}

func buildVLESSWSTLS(opts Options) (Node, error) {
	if opts.UUID == "" {
		return Node{}, fmt.Errorf("UUID обязателен")
	}
	if opts.CertFile == "" || opts.KeyFile == "" {
		return Node{}, fmt.Errorf("для WS+TLS нужны пути certificateFile и keyFile")
	}
	if opts.Path == "" {
		opts.Path = "/solopanel-ws"
	}
	if !strings.HasPrefix(opts.Path, "/") {
		opts.Path = "/" + opts.Path
	}
	wsSettings := map[string]any{"path": opts.Path}
	if opts.ServerName != "" {
		wsSettings["headers"] = map[string]any{"Host": opts.ServerName}
	}
	tlsSettings := map[string]any{
		"certificates": []any{
			map[string]any{
				"certificateFile": opts.CertFile,
				"keyFile":         opts.KeyFile,
			},
		},
	}
	if opts.ServerName != "" {
		tlsSettings["serverName"] = opts.ServerName
	}
	return Node{
		Tag:      opts.Tag,
		Listen:   opts.Listen,
		Port:     opts.Port,
		Protocol: "vless",
		Settings: map[string]any{
			"clients": []any{
				map[string]any{"id": opts.UUID, "flow": ""},
			},
			"decryption": "none",
		},
		StreamSettings: map[string]any{
			"network":     "ws",
			"security":    "tls",
			"wsSettings":  wsSettings,
			"tlsSettings": tlsSettings,
		},
		Sniffing: map[string]any{
			"enabled":      true,
			"destOverride": []any{"http", "tls", "quic"},
			"routeOnly":    true,
		},
	}, nil
}

func buildShadowsocks2022(opts Options) (Node, error) {
	if opts.Method == "" {
		opts.Method = "2022-blake3-aes-256-gcm"
	}
	if !strings.HasPrefix(opts.Method, "2022-") {
		return Node{}, fmt.Errorf("пресет поддерживает только методы Shadowsocks 2022")
	}
	if opts.Password == "" {
		return Node{}, fmt.Errorf("пароль Shadowsocks 2022 обязателен")
	}
	return Node{
		Tag:      opts.Tag,
		Listen:   opts.Listen,
		Port:     opts.Port,
		Protocol: "shadowsocks",
		Settings: map[string]any{
			"method":   opts.Method,
			"password": opts.Password,
			"network":  "tcp,udp",
		},
		Sniffing: map[string]any{
			"enabled":      true,
			"destOverride": []any{"http", "tls", "quic"},
			"routeOnly":    true,
		},
	}, nil
}

func requireReality(opts Options) error {
	if opts.Target == "" {
		return fmt.Errorf("target REALITY обязателен (например, www.microsoft.com:443)")
	}
	if opts.ServerName == "" {
		return fmt.Errorf("serverName REALITY обязателен")
	}
	if opts.PrivateKey == "" {
		return fmt.Errorf("приватный ключ REALITY обязателен")
	}
	if opts.ShortID == "" {
		return fmt.Errorf("shortId REALITY обязателен")
	}
	return nil
}
