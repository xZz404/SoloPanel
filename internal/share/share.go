// Package share builds client links and terminal QR codes.
package share

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/mdp/qrterminal/v3"

	"github.com/xZz404/SoloPanel/internal/config"
)

// Options controls link generation.
type Options struct {
	Host      string
	PublicKey string
	Port      int // optional override; 0 uses the inbound port
}

// Link builds a vless:// or ss:// URL for an inbound.
func Link(node config.Node, opts Options) (string, error) {
	if node.Protocol != "vless" && node.Protocol != "shadowsocks" {
		return "", fmt.Errorf("ссылки поддерживаются только для VLESS и Shadowsocks")
	}
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		return "", fmt.Errorf("не указан публичный адрес сервера")
	}
	port := node.Port
	if opts.Port > 0 {
		port = opts.Port
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("некорректный порт %d", port)
	}
	hostPort := net.JoinHostPort(stripBrackets(host), strconv.Itoa(port))
	if node.Protocol == "shadowsocks" {
		return shadowsocksLink(node, hostPort)
	}
	return vlessLink(node, hostPort, opts)
}

func vlessLink(node config.Node, hostPort string, opts Options) (string, error) {
	id, flow := firstClient(node.Settings)
	if id == "" {
		return "", fmt.Errorf("в inbound нет client id")
	}
	network := node.Network()
	security := node.Security()
	query := url.Values{}
	query.Set("type", network)
	if network == "" {
		query.Set("type", "tcp")
	}
	query.Set("encryption", "none")
	if flow != "" {
		query.Set("flow", flow)
	}

	switch network {
	case "ws":
		ws := config.NestedMap(node.StreamSettings, "wsSettings")
		if path, _ := ws["path"].(string); path != "" {
			query.Set("path", path)
		}
		hostHeader := config.NestedString(ws, "headers", "Host")
		if hostHeader == "" {
			hostHeader = serverName(node)
		}
		if hostHeader != "" {
			query.Set("host", hostHeader)
		}
	case "xhttp", "splithttp":
		xhttp := config.NestedMap(node.StreamSettings, "xhttpSettings")
		if xhttp == nil {
			xhttp = config.NestedMap(node.StreamSettings, "splithttpSettings")
		}
		if path, _ := xhttp["path"].(string); path != "" {
			query.Set("path", path)
		}
		if mode, _ := xhttp["mode"].(string); mode != "" {
			query.Set("mode", mode)
		}
	}

	switch security {
	case "reality":
		reality := config.NestedMap(node.StreamSettings, "realitySettings")
		serverName := firstString(reality["serverNames"])
		if serverName == "" {
			return "", fmt.Errorf("в realitySettings нет serverNames")
		}
		if opts.PublicKey == "" {
			return "", fmt.Errorf("для REALITY нужен публичный ключ (pbk)")
		}
		query.Set("security", "reality")
		query.Set("sni", serverName)
		query.Set("fp", "chrome")
		query.Set("pbk", opts.PublicKey)
		if shortID := firstString(reality["shortIds"]); shortID != "" {
			query.Set("sid", shortID)
		}
		query.Set("spx", "/")
	case "tls":
		tls := config.NestedMap(node.StreamSettings, "tlsSettings")
		serverName := ""
		if tls != nil {
			serverName, _ = tls["serverName"].(string)
		}
		if serverName == "" {
			serverName = serverNameFromHostPort(hostPort)
		}
		query.Set("security", "tls")
		query.Set("fp", "chrome")
		query.Set("sni", serverName)
	}

	link := url.URL{
		Scheme:   "vless",
		User:     url.User(id),
		Host:     hostPort,
		RawQuery: query.Encode(),
		Fragment: node.Tag,
	}
	return link.String(), nil
}

func shadowsocksLink(node config.Node, hostPort string) (string, error) {
	method, _ := node.Settings["method"].(string)
	password, _ := node.Settings["password"].(string)
	if method == "" || password == "" {
		return "", fmt.Errorf("в Shadowsocks inbound нет method/password")
	}
	userInfo := base64.RawURLEncoding.EncodeToString([]byte(method + ":" + password))
	link := url.URL{
		Scheme:   "ss",
		User:     url.User(userInfo),
		Host:     hostPort,
		Fragment: node.Tag,
	}
	return link.String(), nil
}

// RenderQR returns an ANSI-free Unicode QR code that can be shown in a terminal.
func RenderQR(link string) (string, error) {
	if strings.TrimSpace(link) == "" {
		return "", fmt.Errorf("пустая ссылка")
	}
	var buf bytes.Buffer
	qrterminal.GenerateHalfBlock(link, qrterminal.L, &buf)
	return buf.String(), nil
}

func firstClient(settings map[string]any) (string, string) {
	clients, ok := settings["clients"].([]any)
	if !ok {
		return "", ""
	}
	for _, client := range clients {
		if object, ok := client.(map[string]any); ok {
			if id, ok := object["id"].(string); ok && id != "" {
				flow, _ := object["flow"].(string)
				return id, flow
			}
		}
	}
	return "", ""
}

func firstString(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && text != "" {
				return text
			}
		}
	case []string:
		if len(typed) > 0 {
			return typed[0]
		}
	case string:
		return typed
	}
	return ""
}

func serverName(node config.Node) string {
	if tls := config.NestedMap(node.StreamSettings, "tlsSettings"); tls != nil {
		if name, _ := tls["serverName"].(string); name != "" {
			return name
		}
	}
	if reality := config.NestedMap(node.StreamSettings, "realitySettings"); reality != nil {
		return firstString(reality["serverNames"])
	}
	return ""
}

func stripBrackets(host string) string {
	return strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(host), "]"), "[")
}

func serverNameFromHostPort(hostPort string) string {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		return hostPort
	}
	return host
}
