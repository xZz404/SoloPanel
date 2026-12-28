package share

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/xZz404/SoloPanel/internal/config"
)

func realityNode(t *testing.T) config.Node {
	t.Helper()
	node, err := config.BuildPreset(config.KindInbound, "vless-reality-vision", config.Options{
		Tag:        "vless-reality",
		Port:       443,
		Target:     "www.microsoft.com:443",
		ServerName: "www.microsoft.com",
		UUID:       "11111111-1111-1111-1111-111111111111",
		PrivateKey: "private-key",
		ShortID:    "0123456789abcdef",
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	return node
}

func TestRealityLink(t *testing.T) {
	link, err := Link(realityNode(t), Options{Host: "203.0.113.10", PublicKey: "public-key"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.Scheme != "vless" || parsed.User.Username() != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("unexpected link: %s", link)
	}
	if parsed.Host != "203.0.113.10:443" {
		t.Fatalf("host = %q", parsed.Host)
	}
	query := parsed.Query()
	for key, wanted := range map[string]string{
		"type":       "tcp",
		"flow":       "xtls-rprx-vision",
		"security":   "reality",
		"sni":        "www.microsoft.com",
		"fp":         "chrome",
		"pbk":        "public-key",
		"sid":        "0123456789abcdef",
		"spx":        "/",
		"encryption": "none",
	} {
		if got := query.Get(key); got != wanted {
			t.Errorf("query[%s] = %q, want %q", key, got, wanted)
		}
	}
	if parsed.Fragment != "vless-reality" {
		t.Fatalf("fragment = %q", parsed.Fragment)
	}
}

func TestXHTTPLink(t *testing.T) {
	node, err := config.BuildPreset(config.KindInbound, "vless-xhttp-reality", config.Options{
		Tag:        "xhttp",
		Port:       8443,
		Target:     "www.microsoft.com:443",
		ServerName: "www.microsoft.com",
		Path:       "/custom",
		UUID:       "11111111-1111-1111-1111-111111111111",
		PrivateKey: "private-key",
		ShortID:    "abcd",
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	link, err := Link(node, Options{Host: "vpn.example.com", PublicKey: "pk"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	query := parsed.Query()
	if query.Get("type") != "xhttp" || query.Get("path") != "/custom" || query.Get("mode") != "auto" {
		t.Fatalf("unexpected xhttp query: %v", query)
	}
	if query.Get("flow") != "" {
		t.Fatalf("xhttp link unexpectedly contains flow=%q", query.Get("flow"))
	}
}

func TestWSTLSLink(t *testing.T) {
	node, err := config.BuildPreset(config.KindInbound, "vless-ws-tls", config.Options{
		Tag:        "ws",
		Port:       443,
		UUID:       "11111111-1111-1111-1111-111111111111",
		ServerName: "vpn.example.com",
		CertFile:   "/etc/ssl/site.pem",
		KeyFile:    "/etc/ssl/site.key",
		Path:       "/ws",
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	link, err := Link(node, Options{Host: "vpn.example.com"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	query := parsed.Query()
	if query.Get("security") != "tls" || query.Get("type") != "ws" || query.Get("path") != "/ws" {
		t.Fatalf("unexpected ws query: %v", query)
	}
	if query.Get("sni") != "vpn.example.com" {
		t.Fatalf("sni = %q", query.Get("sni"))
	}
	if query.Get("pbk") != "" {
		t.Fatalf("TLS link has public key: %v", query)
	}
}

func TestIPv6Link(t *testing.T) {
	link, err := Link(realityNode(t), Options{Host: "2001:db8::1", PublicKey: "pk"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.Host != "[2001:db8::1]:443" {
		t.Fatalf("IPv6 host = %q", parsed.Host)
	}
}

func TestShadowsocksLink(t *testing.T) {
	node, err := config.BuildPreset(config.KindInbound, "shadowsocks-2022", config.Options{
		Tag:      "ss",
		Port:     8388,
		Password: "c2VjcmV0",
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	link, err := Link(node, Options{Host: "203.0.113.10"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.Scheme != "ss" {
		t.Fatalf("scheme = %q", parsed.Scheme)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parsed.User.Username())
	if err != nil {
		t.Fatalf("decode user: %v", err)
	}
	if string(decoded) != "2022-blake3-aes-256-gcm:c2VjcmV0" {
		t.Fatalf("decoded user = %q", decoded)
	}
}

func TestLinkErrors(t *testing.T) {
	node := realityNode(t)
	if _, err := Link(node, Options{Host: "", PublicKey: "pk"}); err == nil {
		t.Fatal("missing host accepted")
	}
	if _, err := Link(node, Options{Host: "example.com"}); err == nil {
		t.Fatal("missing REALITY public key accepted")
	}
}

func TestRenderQR(t *testing.T) {
	link, err := Link(realityNode(t), Options{Host: "203.0.113.10", PublicKey: "pk"})
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	qr, err := RenderQR(link)
	if err != nil {
		t.Fatalf("RenderQR: %v", err)
	}
	if len(qr) < 100 || !strings.ContainsAny(qr, "█▀▄") {
		t.Fatalf("QR does not look like a QR code: %q", qr)
	}
}
