package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/security"
)

func TestApplyConfigSyncsActiveUFW(t *testing.T) {
	application := testApp(t)
	ctx := context.Background()
	if _, err := application.Init(ctx, InitOptions{Port: 24443, Host: "203.0.113.10"}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	dir := t.TempDir()
	ufwLog := filepath.Join(dir, "ufw.log")
	ufw := filepath.Join(dir, "ufw")
	script := `#!/bin/sh
echo "$*" >> "` + ufwLog + `"
if [ "$1" = "status" ]; then echo "Status: active"; fi
exit 0
`
	if err := os.WriteFile(ufw, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	sshd := filepath.Join(dir, "sshd")
	if err := os.WriteFile(sshd, []byte("#!/bin/sh\nprintf 'port 22\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	application.Security = &security.Manager{
		UFW:         ufw,
		SSHD:        sshd,
		Store:       application.Store,
		XrayService: "xray",
	}

	cfg, err := application.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Inbounds = append(cfg.Inbounds, config.Node{
		Tag:      "extra",
		Port:     9443,
		Protocol: "vless",
		Settings: map[string]any{"decryption": "none"},
	})
	if _, err := application.ApplyConfig(ctx, cfg, false); err != nil {
		t.Fatalf("ApplyConfig: %v", err)
	}
	settings, err := application.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"22/tcp", "24443/tcp", "9443/tcp"}
	if strings.Join(settings.UFWManagedPorts, ",") != strings.Join(want, ",") {
		t.Fatalf("managed ports = %#v, want %#v", settings.UFWManagedPorts, want)
	}
	data, err := os.ReadFile(ufwLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"allow 22/tcp", "allow 24443/tcp", "allow 9443/tcp"} {
		if !strings.Contains(string(data), rule) {
			t.Fatalf("UFW was not synced with %q:\n%s", rule, data)
		}
	}
}
