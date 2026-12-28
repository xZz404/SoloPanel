package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRoundTripPreservesUnknownSections(t *testing.T) {
	input := `{
  "log": {"loglevel": "warning"},
  "inbounds": [{
    "tag": "vless-in",
    "listen": "0.0.0.0",
    "port": 443,
    "protocol": "vless",
    "settings": {"clients": [{"id": "11111111-1111-1111-1111-111111111111"}], "decryption": "none"},
    "streamSettings": {"network": "tcp", "security": "reality"},
    "mark": 123
  }],
  "outbounds": [{"tag": "direct", "protocol": "freedom", "settings": {}}],
  "routing": {
    "domainStrategy": "AsIs",
    "rules": [{"type": "field", "ip": ["geoip:private"], "outboundTag": "direct"}],
    "customRoutingKey": {"nested": [1, 2, 3]}
  },
  "dns": {"servers": ["1.1.1.1"]},
  "policy": {"levels": {"0": {"handshake": 4}}}
}`

	cfg, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := cfg.Extras["dns"]; !ok {
		t.Fatal("dns section was not preserved")
	}
	if _, ok := cfg.Extras["policy"]; !ok {
		t.Fatal("policy section was not preserved")
	}
	if cfg.Inbounds[0].Extras["mark"] == nil {
		t.Fatal("unknown inbound property was not preserved")
	}
	if cfg.Routing == nil || cfg.Routing.Extras["customRoutingKey"] == nil {
		t.Fatal("unknown routing property was not preserved")
	}
	if len(cfg.Inbounds) != 1 || cfg.Inbounds[0].Tag != "vless-in" {
		t.Fatalf("unexpected inbounds: %#v", cfg.Inbounds)
	}

	data, err := cfg.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	roundTrip, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse(round trip): %v\n%s", err, data)
	}
	if _, ok := roundTrip.Extras["policy"]; !ok {
		t.Fatal("policy section was lost after round trip")
	}
	if _, ok := roundTrip.Inbounds[0].Extras["mark"]; !ok {
		t.Fatal("node extras were lost after round trip")
	}
	if !reflect.DeepEqual(cfg.Routing.Rules, roundTrip.Routing.Rules) {
		t.Fatalf("routing rules changed: %#v vs %#v", cfg.Routing.Rules, roundTrip.Routing.Rules)
	}
	if !strings.Contains(string(data), `"customRoutingKey"`) {
		t.Fatalf("custom routing key missing from output:\n%s", data)
	}
}

func TestConfigNodeHelpers(t *testing.T) {
	cfg := &Config{
		Inbounds: []Node{
			{Tag: "one", Protocol: "vless"},
			{Tag: "two", Protocol: "shadowsocks"},
		},
		Outbounds: []Node{{Tag: "direct", Protocol: "freedom"}},
	}
	if index, node := cfg.FindInbound("two"); index != 1 || node == nil || node.Protocol != "shadowsocks" {
		t.Fatalf("FindInbound = %d, %#v", index, node)
	}
	if err := cfg.AddInbound(Node{Tag: "one", Protocol: "vless"}); err == nil {
		t.Fatal("duplicate inbound tag was accepted")
	}
	if got := cfg.UniqueTag("direct"); got != "direct-2" {
		t.Fatalf("UniqueTag = %q", got)
	}
	if !cfg.RemoveInbound("one") || cfg.RemoveInbound("missing") {
		t.Fatal("RemoveInbound returned unexpected result")
	}
	if tags := cfg.OutboundTags(); !reflect.DeepEqual(tags, []string{"direct"}) {
		t.Fatalf("OutboundTags = %#v", tags)
	}

	jsonNode, err := json.Marshal(Node{Tag: "x", Port: 8443, Protocol: "vless", Settings: map[string]any{"decryption": "none"}})
	if err != nil {
		t.Fatalf("Marshal node: %v", err)
	}
	var decoded Node
	if err := json.Unmarshal(jsonNode, &decoded); err != nil {
		t.Fatalf("Unmarshal node: %v", err)
	}
	if decoded.Tag != "x" || decoded.Port != 8443 || decoded.Protocol != "vless" {
		t.Fatalf("unexpected decoded node: %#v", decoded)
	}
}

func TestRoutingAddDeleteRule(t *testing.T) {
	cfg := &Config{}
	routing := cfg.EnsureRouting()
	if routing.DomainStrategy != "AsIs" {
		t.Fatalf("default domainStrategy = %q", routing.DomainStrategy)
	}
	if err := routing.AddRule("direct", []string{"geosite:private", " domain:example.com ", "geosite:private"}, []string{"10.0.0.0/8"}); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	if len(routing.Rules) != 1 {
		t.Fatalf("rules = %d", len(routing.Rules))
	}
	rule := routing.Rules[0]
	if got := RuleTarget(rule); got != "direct" {
		t.Fatalf("RuleTarget = %q", got)
	}
	if domains := RuleDomains(rule); !reflect.DeepEqual(domains, []string{"geosite:private", "domain:example.com"}) {
		t.Fatalf("domains = %#v", domains)
	}
	if ips := RuleIPs(rule); !reflect.DeepEqual(ips, []string{"10.0.0.0/8"}) {
		t.Fatalf("ips = %#v", ips)
	}
	if err := routing.AddRule("", nil, nil); err == nil {
		t.Fatal("empty rule was accepted")
	}
	if err := routing.AddRule("direct", nil, nil); err == nil {
		t.Fatal("rule without conditions was accepted")
	}
	if err := routing.DeleteRule(0); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}
	if len(routing.Rules) != 0 {
		t.Fatalf("rules after delete = %d", len(routing.Rules))
	}
	if err := routing.DeleteRule(0); err == nil {
		t.Fatal("deleting a missing rule succeeded")
	}
}

func TestNodeNetworkAndSecurityHelpers(t *testing.T) {
	node := Node{
		StreamSettings: map[string]any{
			"network":         "reality",
			"security":        "tcp",
			"realitySettings": map[string]any{"serverNames": []any{"example.com"}},
		},
	}
	if got := node.Network(); got != "reality" {
		t.Fatalf("Network = %q", got)
	}
	if got := node.Security(); got != "tcp" {
		t.Fatalf("Security = %q", got)
	}
	if got := NestedString(node.StreamSettings, "realitySettings", "serverNames"); got != "" {
		t.Fatalf("NestedString on array = %q", got)
	}
	if got := NestedMap(node.StreamSettings, "realitySettings"); got == nil {
		t.Fatal("NestedMap returned nil")
	}
}
