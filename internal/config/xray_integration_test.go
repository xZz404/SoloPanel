package config

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/xZz404/SoloPanel/internal/xray"
)

// TestPresetsAcceptedByXray runs the generated presets through the real Xray
// binary when SOLOPANEL_TEST_XRAY_BIN is set. It is skipped elsewhere.
func TestPresetsAcceptedByXray(t *testing.T) {
	bin := strings.TrimSpace(os.Getenv("SOLOPANEL_TEST_XRAY_BIN"))
	if bin == "" {
		t.Skip("SOLOPANEL_TEST_XRAY_BIN is not set")
	}
	geo := strings.TrimSpace(os.Getenv("SOLOPANEL_TEST_GEO_DIR"))
	ctx := context.Background()

	ssPassword, err := xray.ShadowsocksKey("2022-blake3-aes-256-gcm")
	if err != nil {
		t.Fatalf("ShadowsocksKey: %v", err)
	}
	presets := []struct {
		id   string
		opts Options
	}{
		{
			id: "vless-reality-vision",
			opts: Options{
				Tag:        "reality",
				Port:       24443,
				Target:     "www.cloudflare.com:443",
				ServerName: "www.cloudflare.com",
				UUID:       "11111111-1111-1111-1111-111111111111",
				PrivateKey: "qEQgyx7oDLbwQx6h-N3fQ3qdwWuXtIwlZ4M9vcPvkG4",
				ShortID:    "0123456789abcdef",
			},
		},
		{
			id: "vless-xhttp-reality",
			opts: Options{
				Tag:        "xhttp",
				Port:       24444,
				Target:     "www.cloudflare.com:443",
				ServerName: "www.cloudflare.com",
				Path:       "/solopanel-xhttp",
				UUID:       "11111111-1111-1111-1111-111111111111",
				PrivateKey: "qEQgyx7oDLbwQx6h-N3fQ3qdwWuXtIwlZ4M9vcPvkG4",
				ShortID:    "0123456789abcdef",
			},
		},
		{
			id: "shadowsocks-2022",
			opts: Options{
				Tag:      "ss",
				Port:     24445,
				Password: ssPassword,
			},
		},
	}
	for _, test := range presets {
		t.Run(test.id, func(t *testing.T) {
			node, err := BuildPreset(KindInbound, test.id, test.opts)
			if err != nil {
				t.Fatalf("BuildPreset: %v", err)
			}
			freedom, _ := BuildPreset(KindOutbound, "freedom", Options{Tag: "direct"})
			block, _ := BuildPreset(KindOutbound, "blackhole", Options{Tag: "block"})
			cfg := &Config{Inbounds: []Node{node}, Outbounds: []Node{freedom, block}}
			data, err := cfg.Bytes()
			if err != nil {
				t.Fatalf("Bytes: %v", err)
			}
			path := t.TempDir() + "/config.json"
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			if err := xray.New(bin).TestConfig(ctx, path, geo); err != nil {
				t.Fatalf("xray rejected generated config: %v", err)
			}
		})
	}
}
