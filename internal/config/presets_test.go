package config

import (
	"encoding/json"
	"strings"
	"testing"
)

var testRealityOptions = Options{
	Tag:        "reality-in",
	Listen:     "0.0.0.0",
	Port:       443,
	Target:     "www.microsoft.com:443",
	ServerName: "www.microsoft.com",
	UUID:       "11111111-1111-1111-1111-111111111111",
	PrivateKey: "private-key-value",
	ShortID:    "0123456789abcdef",
}

func TestBuildRealityVisionPreset(t *testing.T) {
	node, err := BuildPreset(KindInbound, "vless-reality-vision", testRealityOptions)
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	if node.Protocol != "vless" || node.Port != 443 || node.Tag != "reality-in" {
		t.Fatalf("unexpected node: %#v", node)
	}
	reality := NestedMap(node.StreamSettings, "realitySettings")
	if got := NestedString(reality, "target"); got != "www.microsoft.com:443" {
		t.Fatalf("reality target = %q", got)
	}
	if got := NestedString(node.StreamSettings, "realitySettings", "privateKey"); got != "private-key-value" {
		t.Fatalf("private key = %q", got)
	}
	clients := node.Settings["clients"].([]any)
	client := clients[0].(map[string]any)
	if client["flow"] != "xtls-rprx-vision" {
		t.Fatalf("flow = %#v", client["flow"])
	}
	if got := NestedString(node.StreamSettings, "security"); got != "reality" {
		t.Fatalf("security = %q", got)
	}
}

func TestBuildXHTTPRealityPreset(t *testing.T) {
	opts := testRealityOptions
	opts.Path = "solopanel-xhttp"
	node, err := BuildPreset(KindInbound, "vless-xhttp-reality", opts)
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	if node.Network() != "xhttp" {
		t.Fatalf("network = %q", node.Network())
	}
	xhttp := NestedMap(node.StreamSettings, "xhttpSettings")
	if got := NestedString(xhttp, "path"); got != "/solopanel-xhttp" {
		t.Fatalf("path = %q", got)
	}
	clients := node.Settings["clients"].([]any)
	client := clients[0].(map[string]any)
	if client["flow"] != "" {
		t.Fatalf("xhttp flow = %#v", client["flow"])
	}
}

func TestBuildWSTLSPreset(t *testing.T) {
	opts := Options{
		Tag:        "ws-in",
		Port:       8443,
		UUID:       "11111111-1111-1111-1111-111111111111",
		ServerName: "example.com",
		CertFile:   "/etc/ssl/cert.pem",
		KeyFile:    "/etc/ssl/key.pem",
	}
	node, err := BuildPreset(KindInbound, "vless-ws-tls", opts)
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	if node.Network() != "ws" || node.Security() != "tls" {
		t.Fatalf("transport = %s/%s", node.Network(), node.Security())
	}
	if got := NestedString(node.StreamSettings, "wsSettings", "path"); got != "/solopanel-ws" {
		t.Fatalf("default ws path = %q", got)
	}
	if got := NestedString(node.StreamSettings, "wsSettings", "headers", "Host"); got != "example.com" {
		t.Fatalf("ws host = %q", got)
	}
	certs := NestedMap(node.StreamSettings, "tlsSettings")
	if certs["certificates"] == nil {
		t.Fatalf("certificates missing: %#v", certs)
	}
}

func TestBuildShadowsocks2022Preset(t *testing.T) {
	node, err := BuildPreset(KindInbound, "shadowsocks-2022", Options{
		Tag:      "ss-in",
		Port:     8388,
		Password: "bm90LWEtcmVhbC1wYXNzd29yZA==",
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	if node.Protocol != "shadowsocks" {
		t.Fatalf("protocol = %q", node.Protocol)
	}
	if got := NestedString(node.Settings, "method"); got != "2022-blake3-aes-256-gcm" {
		t.Fatalf("method = %q", got)
	}
}

func TestBuildPresetValidation(t *testing.T) {
	if _, err := BuildPreset(KindInbound, "vless-reality-vision", Options{}); err == nil {
		t.Fatal("empty REALITY options were accepted")
	}
	if _, err := BuildPreset("bogus", "freedom", Options{Tag: "x"}); err == nil {
		t.Fatal("unknown kind was accepted")
	}
	if _, err := BuildPreset(KindInbound, "vless-ws-tls", Options{Tag: "x", Port: 443, UUID: "id"}); err == nil {
		t.Fatal("WS+TLS without certificate was accepted")
	}
	node, err := BuildPreset(KindOutbound, "freedom", Options{Tag: "direct"})
	if err != nil {
		t.Fatalf("freedom: %v", err)
	}
	if node.Protocol != "freedom" {
		t.Fatalf("freedom protocol = %q", node.Protocol)
	}
	block, err := BuildPreset(KindOutbound, "blackhole", Options{Tag: "block"})
	if err != nil || block.Protocol != "blackhole" {
		t.Fatalf("blackhole: %#v, %v", block, err)
	}
}

func TestRealityPresetProducesValidJSON(t *testing.T) {
	node, err := BuildPreset(KindInbound, "vless-reality-vision", testRealityOptions)
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	data, err := json.Marshal(node)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	for _, expected := range []string{
		`"protocol":"vless"`,
		`"target":"www.microsoft.com:443"`,
		`"security":"reality"`,
		`"flow":"xtls-rprx-vision"`,
	} {
		if !strings.Contains(string(data), expected) {
			t.Fatalf("expected %s in %s", expected, data)
		}
	}
}
