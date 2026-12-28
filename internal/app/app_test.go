package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeXray(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "xray")
	script := `#!/bin/sh
case "$1" in
uuid) echo "11111111-1111-1111-1111-111111111111" ;;
x25519)
  echo "PrivateKey: fake-private-key"
  echo "Password (PublicKey): fake-public-key"
  ;;
version) echo "Xray 26.12.22 (fake)" ;;
run) echo "Configuration OK." ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake xray: %v", err)
	}
	return bin
}

func testApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	paths := Paths{
		ConfigFile:    filepath.Join(dir, "xray", "config.json"),
		XrayBinary:    fakeXray(t),
		GeoDir:        filepath.Join(dir, "geo"),
		StateDir:      filepath.Join(dir, "state"),
		StateFile:     filepath.Join(dir, "state", "settings.json"),
		ManagerBinary: filepath.Join(dir, "spl"),
		Service:       "xray",
		TimerName:     "solopanel-geo-update.timer",
		UpdateService: "solopanel-geo-update.service",
	}
	application, err := New(paths)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return application
}

func TestInitCreatesValidConfigAndLink(t *testing.T) {
	application := testApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := application.Init(ctx, InitOptions{Port: 24443, Host: "203.0.113.10"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if result.Port != 24443 || result.Tag != "vless-reality" || result.Link == "" {
		t.Fatalf("result = %#v", result)
	}
	if !strings.HasPrefix(result.Link, "vless://11111111-1111-1111-1111-111111111111@203.0.113.10:24443?") {
		t.Fatalf("unexpected link: %s", result.Link)
	}
	cfg, err := application.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Inbounds) != 1 || cfg.Inbounds[0].Port != 24443 {
		t.Fatalf("inbounds = %#v", cfg.Inbounds)
	}
	if len(cfg.Outbounds) != 2 {
		t.Fatalf("outbounds = %#v", cfg.Outbounds)
	}
	settings, err := application.GetSettings()
	if err != nil || settings.PublicHost != "203.0.113.10" {
		t.Fatalf("settings = %#v, %v", settings, err)
	}
	link, _, err := application.LinkForTag(ctx, "", "")
	if err != nil || link != result.Link {
		t.Fatalf("LinkForTag = %q, %v", link, err)
	}
	if _, err := application.Init(ctx, InitOptions{Port: 24444}); err == nil {
		t.Fatal("Init overwrote an existing config without Force")
	}
}

func TestApplyConfigBacksUpAndRejectsInvalid(t *testing.T) {
	application := testApp(t)
	ctx := context.Background()
	initial, err := application.Init(ctx, InitOptions{Port: 24443, Host: "203.0.113.10"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	first, err := os.ReadFile(application.Paths.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := application.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Log = []byte(`{"loglevel":"debug"}`)
	apply, err := application.ApplyConfig(ctx, cfg, false)
	if err != nil {
		t.Fatalf("ApplyConfig: %v", err)
	}
	if apply.Backup != application.Paths.ConfigFile+".bak" {
		t.Fatalf("backup path = %q", apply.Backup)
	}
	backup, err := os.ReadFile(apply.Backup)
	if err != nil || string(backup) != string(first) {
		t.Fatalf("backup does not match previous config")
	}
	if _, err := application.ApplyConfigBytes(ctx, []byte("{broken"), false); err == nil {
		t.Fatal("broken JSON was accepted")
	}
	_ = initial
}

func TestDeleteReferencedOutboundIsRejected(t *testing.T) {
	application := testApp(t)
	ctx := context.Background()
	if _, err := application.Init(ctx, InitOptions{Port: 24443, Host: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.DeleteOutbound(ctx, 0, false); err == nil {
		t.Fatal("outbound referenced by routing was deleted")
	}
}

func TestAddRuleAndRenameReferences(t *testing.T) {
	application := testApp(t)
	ctx := context.Background()
	if _, err := application.Init(ctx, InitOptions{Port: 24443, Host: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.AddRule(ctx, "direct", []string{"geosite:private", "domain:example.com"}, []string{"10.0.0.0/8"}, false); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	cfg, err := application.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Routing == nil || len(cfg.Routing.Rules) != 2 {
		t.Fatalf("rules = %#v", cfg.Routing)
	}
	if _, err := application.AddRule(ctx, "missing", []string{"example.com"}, nil, false); err == nil {
		t.Fatal("rule for missing outbound accepted")
	}
	// Rename inbound and verify that inboundTag references are updated.
	cfg, _ = application.LoadConfig()
	node := cfg.Inbounds[0]
	node.Tag = "renamed"
	if _, err := application.ReplaceInbound(ctx, 0, node, false); err != nil {
		t.Fatalf("ReplaceInbound: %v", err)
	}
	cfg, _ = application.LoadConfig()
	if cfg.Inbounds[0].Tag != "renamed" {
		t.Fatalf("tag = %q", cfg.Inbounds[0].Tag)
	}
}
