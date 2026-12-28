package xray

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "xray")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	return path
}

func TestParseVersion(t *testing.T) {
	version, err := ParseVersion("Xray 26.12.22 (Xray, Penetrates Everything.) 676eaf6 (go1.27.3 linux/amd64)\nA unified platform for anti-censorship.\n")
	if err != nil {
		t.Fatalf("ParseVersion: %v", err)
	}
	if version != "26.12.22" {
		t.Fatalf("version = %q", version)
	}
	if _, err := ParseVersion("no version here"); err == nil {
		t.Fatal("ParseVersion accepted garbage")
	}
}

func TestParseX25519BothFormats(t *testing.T) {
	current, err := ParseX25519("PrivateKey: private-current\nPassword (PublicKey): public-current\nHash32: ignored\n")
	if err != nil {
		t.Fatalf("current format: %v", err)
	}
	if current.Private != "private-current" || current.Public != "public-current" {
		t.Fatalf("current keys = %#v", current)
	}
	old, err := ParseX25519("Private key: private-old\nPublic key: public-old\n")
	if err != nil {
		t.Fatalf("old format: %v", err)
	}
	if old.Private != "private-old" || old.Public != "public-old" {
		t.Fatalf("old keys = %#v", old)
	}
	if _, err := ParseX25519("PrivateKey: only-one\n"); err == nil {
		t.Fatal("incomplete key output was accepted")
	}
}

func TestClientCommands(t *testing.T) {
	bin := writeScript(t, `
case "$1" in
uuid) echo "11111111-1111-1111-1111-111111111111" ;;
x25519)
  if [ "$2" = "-i" ]; then
    echo "PrivateKey: $3"
    echo "Password (PublicKey): derived-public"
  else
    echo "PrivateKey: generated-private"
    echo "Password (PublicKey): generated-public"
  fi
  ;;
version) echo "Xray 26.12.22 (test) commit (go1.27 linux/amd64)" ;;
run) echo "Configuration OK." ;;
*) exit 9 ;;
esac
`)
	client := New(bin)
	ctx := context.Background()
	version, err := client.Version(ctx)
	if err != nil || version != "26.12.22" {
		t.Fatalf("Version = %q, %v", version, err)
	}
	id, err := client.UUID(ctx)
	if err != nil || id != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("UUID = %q, %v", id, err)
	}
	keys, err := client.X25519(ctx)
	if err != nil || keys.Private != "generated-private" || keys.Public != "generated-public" {
		t.Fatalf("X25519 = %#v, %v", keys, err)
	}
	public, err := client.PublicKey(ctx, "private")
	if err != nil || public != "derived-public" {
		t.Fatalf("PublicKey = %q, %v", public, err)
	}
	if err := client.TestConfig(ctx, "/tmp/config.json", "/tmp/geo"); err != nil {
		t.Fatalf("TestConfig: %v", err)
	}
}

func TestTestConfigFailureIncludesOutput(t *testing.T) {
	bin := writeScript(t, `
echo "Failed to start: invalid config"
exit 2
`)
	err := TestConfigWithBinary(context.Background(), bin, "/tmp/config.json", "/tmp/geo")
	if err == nil {
		t.Fatal("TestConfigWithBinary returned nil for a broken config")
	}
	if !strings.Contains(err.Error(), "invalid config") {
		t.Fatalf("error does not include xray output: %v", err)
	}
}

func TestTestConfigAcceptsWarnings(t *testing.T) {
	bin := writeScript(t, `
echo "common/errors: warning"
echo "Configuration OK."
exit 0
`)
	if err := TestConfigWithBinary(context.Background(), bin, "/tmp/config.json", ""); err != nil {
		t.Fatalf("warnings caused failure: %v", err)
	}
}

func TestShortIDAndShadowsocksKey(t *testing.T) {
	shortID, err := ShortID()
	if err != nil {
		t.Fatalf("ShortID: %v", err)
	}
	if len(shortID) != 16 || strings.Trim(shortID, "0123456789abcdef") != "" {
		t.Fatalf("short id = %q", shortID)
	}
	key, err := ShadowsocksKey("2022-blake3-aes-256-gcm")
	if err != nil {
		t.Fatalf("ShadowsocksKey: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("decoded key = %d bytes, %v", len(decoded), err)
	}
	if _, err := ShadowsocksKey("unknown"); err == nil {
		t.Fatal("unknown Shadowsocks method accepted")
	}
}
