package security

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xZz404/SoloPanel/internal/config"
	"github.com/xZz404/SoloPanel/internal/state"
)

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write script %s: %v", path, err)
	}
}

type fixture struct {
	manager    *Manager
	ufwLog     string
	systemLog  string
	activeFile string
}

func newFixture(t *testing.T, ufwActive bool) *fixture {
	t.Helper()
	dir := t.TempDir()
	store, err := state.Open(filepath.Join(dir, "state", "settings.json"))
	if err != nil {
		t.Fatalf("state.Open: %v", err)
	}
	fx := &fixture{
		ufwLog:     filepath.Join(dir, "ufw.log"),
		systemLog:  filepath.Join(dir, "systemctl.log"),
		activeFile: filepath.Join(dir, "ufw.active"),
	}
	if ufwActive {
		if err := os.WriteFile(fx.activeFile, []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ufw := filepath.Join(dir, "ufw")
	writeScript(t, ufw, `
echo "$*" >> "`+fx.ufwLog+`"
if [ "$1" = "status" ]; then
  if [ -f "`+fx.activeFile+`" ]; then echo "Status: active"; else echo "Status: inactive"; fi
fi
exit 0`)
	sshd := filepath.Join(dir, "sshd")
	writeScript(t, sshd, `printf 'port 22\nport 2222\n'`)
	systemctl := filepath.Join(dir, "systemctl")
	writeScript(t, systemctl, `
echo "$*" >> "`+fx.systemLog+`"
case "$*" in
  "is-active fail2ban") echo "active" ;;
  "is-enabled fail2ban") echo "enabled" ;;
esac
exit 0`)
	fail2ban := filepath.Join(dir, "fail2ban-client")
	writeScript(t, fail2ban, `
if [ "$1" = "status" ]; then
  printf 'Status\nJail list: sshd, solopanel-xray\n'
fi
exit 0`)
	fx.manager = &Manager{
		UFW:            ufw,
		Fail2banClient: fail2ban,
		Systemctl:      systemctl,
		SSHD:           sshd,
		Store:          store,
		XrayService:    "xray",
		Fail2banDir:    filepath.Join(dir, "fail2ban"),
	}
	return fx
}

func testConfig() *config.Config {
	return &config.Config{
		Log: []byte(`{"loglevel":"warning"}`),
		Inbounds: []config.Node{
			{Tag: "vless", Port: 443, Protocol: "vless"},
			{Tag: "ss", Port: 8388, Protocol: "shadowsocks", Settings: map[string]any{"network": "tcp,udp"}},
			{Tag: "wg", Port: 5353, Protocol: "wireguard"},
		},
	}
}

func TestInboundPortRules(t *testing.T) {
	rules := InboundPortRules(testConfig())
	got := make([]string, len(rules))
	for i, rule := range rules {
		got[i] = rule.String()
	}
	want := []string{"443/tcp", "5353/udp", "8388/tcp", "8388/udp"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rules = %#v, want %#v", got, want)
	}
}

func TestDesiredPortsAlwaysIncludesSSH22(t *testing.T) {
	got := DesiredPorts(testConfig(), []int{2222, 22})
	want := []string{"22/tcp", "2222/tcp", "443/tcp", "5353/udp", "8388/tcp", "8388/udp"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ports = %#v, want %#v", got, want)
	}
	if only := DesiredPorts(nil, nil); !reflect.DeepEqual(only, []string{"22/tcp"}) {
		t.Fatalf("nil config ports = %#v", only)
	}
}

func TestXrayAccessToJournal(t *testing.T) {
	yes := &config.Config{Log: []byte(`{"loglevel":"warning"}`)}
	if !XrayAccessToJournal(yes) {
		t.Fatal("default console access log not detected")
	}
	no := []*config.Config{
		nil,
		{},
		{Log: []byte(`{"loglevel":"warning","access":"none"}`)},
		{Log: []byte(`{"loglevel":"warning","access":"/var/log/xray/access.log"}`)},
		{Log: []byte(`{"logLevel":"none"}`)},
	}
	for i, cfg := range no {
		if XrayAccessToJournal(cfg) {
			t.Errorf("case %d: expected no journal access", i)
		}
	}
}

func TestEnableUFWAddsSSHAndXrayPorts(t *testing.T) {
	fx := newFixture(t, false)
	ctx := context.Background()
	result, err := fx.manager.EnableUFW(ctx, testConfig())
	if err != nil {
		t.Fatalf("EnableUFW: %v", err)
	}
	if !result.Enabled || !result.Active {
		t.Fatalf("result = %#v", result)
	}
	readLog := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	log := readLog(fx.ufwLog)
	for _, expected := range []string{
		"default deny incoming",
		"default allow outgoing",
		"allow 22/tcp",
		"allow 2222/tcp",
		"allow 443/tcp",
		"allow 5353/udp",
		"allow 8388/tcp",
		"allow 8388/udp",
		"--force enable",
	} {
		if !strings.Contains(log, expected) {
			t.Errorf("ufw log does not contain %q:\n%s", expected, log)
		}
	}
	settings, err := fx.manager.Store.Get()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"22/tcp", "2222/tcp", "443/tcp", "5353/udp", "8388/tcp", "8388/udp"}
	if !reflect.DeepEqual(settings.UFWManagedPorts, want) {
		t.Fatalf("managed ports = %#v, want %#v", settings.UFWManagedPorts, want)
	}
}

func TestSyncUFWReplacesStalePorts(t *testing.T) {
	fx := newFixture(t, true)
	ctx := context.Background()
	if _, err := fx.manager.EnableUFW(ctx, testConfig()); err != nil {
		t.Fatalf("EnableUFW: %v", err)
	}
	updated := testConfig()
	updated.Inbounds = []config.Node{{Tag: "vless", Port: 9443, Protocol: "vless"}}
	result, err := fx.manager.SyncUFW(ctx, updated)
	if err != nil {
		t.Fatalf("SyncUFW: %v", err)
	}
	if !contains(result.Added, "9443/tcp") {
		t.Fatalf("added = %#v", result.Added)
	}
	for _, stale := range []string{"443/tcp", "5353/udp", "8388/tcp", "8388/udp"} {
		if !contains(result.Removed, stale) {
			t.Errorf("stale port %s was not removed: %#v", stale, result.Removed)
		}
	}
	data, err := os.ReadFile(fx.ufwLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "--force delete allow 443/tcp") {
		t.Fatalf("delete command missing:\n%s", data)
	}
	settings, _ := fx.manager.Store.Get()
	want := []string{"22/tcp", "2222/tcp", "9443/tcp"}
	if !reflect.DeepEqual(settings.UFWManagedPorts, want) {
		t.Fatalf("managed ports = %#v, want %#v", settings.UFWManagedPorts, want)
	}
}

func TestSyncUFWIfActiveIsNoopWhenInactive(t *testing.T) {
	fx := newFixture(t, false)
	result, err := fx.manager.SyncUFWIfActive(context.Background(), testConfig())
	if err != nil {
		t.Fatalf("SyncUFWIfActive: %v", err)
	}
	if result.Active || result.Enabled || len(result.ManagedPorts) != 0 {
		t.Fatalf("result = %#v", result)
	}
	data, err := os.ReadFile(fx.ufwLog)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "allow ") {
		t.Fatalf("inactive UFW was modified:\n%s", data)
	}
}

func TestDisableUFW(t *testing.T) {
	fx := newFixture(t, true)
	if err := fx.manager.DisableUFW(context.Background()); err != nil {
		t.Fatalf("DisableUFW: %v", err)
	}
	data, _ := os.ReadFile(fx.ufwLog)
	if !strings.Contains(string(data), "--force disable") {
		t.Fatalf("disable command missing:\n%s", data)
	}
}

func TestFail2banLifecycleAndFiles(t *testing.T) {
	fx := newFixture(t, true)
	ctx := context.Background()
	if err := fx.manager.EnableFail2ban(ctx); err != nil {
		t.Fatalf("EnableFail2ban: %v", err)
	}
	filterPath := filepath.Join(fx.manager.Fail2banDir, "filter.d", "solopanel-xray.conf")
	jailPath := filepath.Join(fx.manager.Fail2banDir, "jail.d", "solopanel.conf")
	filter, err := os.ReadFile(filterPath)
	if err != nil {
		t.Fatalf("filter file: %v", err)
	}
	if !strings.Contains(string(filter), "rejected") || !strings.Contains(string(filter), "<HOST>") {
		t.Fatalf("unexpected filter:\n%s", filter)
	}
	jail, err := os.ReadFile(jailPath)
	if err != nil {
		t.Fatalf("jail file: %v", err)
	}
	for _, expected := range []string{
		"[sshd]",
		"[solopanel-xray]",
		"filter = solopanel-xray",
		"_SYSTEMD_UNIT=xray.service",
		"enabled = true",
	} {
		if !strings.Contains(string(jail), expected) {
			t.Errorf("jail file does not contain %q:\n%s", expected, jail)
		}
	}
	systemLog, _ := os.ReadFile(fx.systemLog)
	if !strings.Contains(string(systemLog), "enable fail2ban") || !strings.Contains(string(systemLog), "restart fail2ban") {
		t.Fatalf("fail2ban service was not enabled/restarted:\n%s", systemLog)
	}

	status := fx.manager.Fail2banStatus(ctx)
	if !status.Installed || !status.Active || !status.Enabled {
		t.Fatalf("status = %#v", status)
	}
	if !reflect.DeepEqual(status.Jails, []string{"sshd", "solopanel-xray"}) {
		t.Fatalf("jails = %#v", status.Jails)
	}

	if err := fx.manager.DisableFail2ban(ctx); err != nil {
		t.Fatalf("DisableFail2ban: %v", err)
	}
	systemLog, _ = os.ReadFile(fx.systemLog)
	if !strings.Contains(string(systemLog), "disable --now fail2ban") {
		t.Fatalf("disable command missing:\n%s", systemLog)
	}
}

func TestStatusReportsUFWAndFail2ban(t *testing.T) {
	fx := newFixture(t, true)
	status := fx.manager.Status(context.Background(), testConfig())
	if !status.UFW.Installed || !status.UFW.Active {
		t.Fatalf("UFW status = %#v", status.UFW)
	}
	if !reflect.DeepEqual(status.UFW.SSHPorts, []int{22, 2222}) {
		t.Fatalf("ssh ports = %#v", status.UFW.SSHPorts)
	}
	if !status.XrayAccessToJournal {
		t.Fatal("testConfig log should be journald-compatible")
	}
	if !status.Fail2ban.Installed || !status.Fail2ban.Active || !status.Fail2ban.Enabled {
		t.Fatalf("fail2ban status = %#v", status.Fail2ban)
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
