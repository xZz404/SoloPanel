package security

import (
	"sort"
	"strconv"
	"strings"

	"github.com/xZz404/SoloPanel/internal/config"
)

// PortRule is a UFW port/protocol rule.
type PortRule struct {
	Port  int
	Proto string
}

// String renders a port rule in ufw syntax.
func (r PortRule) String() string {
	return strconv.Itoa(r.Port) + "/" + r.Proto
}

// InboundPortRules extracts the ports and protocols actually used by Xray
// inbounds.
func InboundPortRules(cfg *config.Config) []PortRule {
	if cfg == nil {
		return nil
	}
	seen := map[string]PortRule{}
	for _, inbound := range cfg.Inbounds {
		if inbound.Port < 1 || inbound.Port > 65535 {
			continue
		}
		for _, proto := range inboundProtocols(inbound) {
			rule := PortRule{Port: inbound.Port, Proto: proto}
			seen[rule.String()] = rule
		}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]PortRule, 0, len(keys))
	for _, key := range keys {
		result = append(result, seen[key])
	}
	return result
}

func inboundProtocols(inbound config.Node) []string {
	network := strings.ToLower(strings.TrimSpace(config.NestedString(inbound.Settings, "network")))
	if network != "" {
		hasTCP, hasUDP := false, false
		for _, part := range strings.Split(network, ",") {
			switch strings.TrimSpace(part) {
			case "tcp":
				hasTCP = true
			case "udp":
				hasUDP = true
			}
		}
		if hasTCP || hasUDP {
			result := make([]string, 0, 2)
			if hasTCP {
				result = append(result, "tcp")
			}
			if hasUDP {
				result = append(result, "udp")
			}
			return result
		}
	}
	switch strings.ToLower(strings.TrimSpace(inbound.Protocol)) {
	case "shadowsocks":
		return []string{"tcp", "udp"}
	case "wireguard", "hysteria":
		return []string{"udp"}
	case "socks":
		if udp, ok := inbound.Settings["udp"].(bool); ok && udp {
			return []string{"tcp", "udp"}
		}
		return []string{"tcp"}
	default:
		return []string{"tcp"}
	}
}

// DesiredPorts merges SSH and Xray ports into deterministic ufw rules.
// Port 22/tcp is always included, even when no sshd is installed.
func DesiredPorts(cfg *config.Config, sshPorts []int) []string {
	seen := map[string]struct{}{"22/tcp": {}}
	for _, port := range sshPorts {
		if port > 0 && port <= 65535 {
			seen[PortRule{Port: port, Proto: "tcp"}.String()] = struct{}{}
		}
	}
	for _, rule := range InboundPortRules(cfg) {
		seen[rule.String()] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for rule := range seen {
		result = append(result, rule)
	}
	sort.Strings(result)
	return result
}

func sortInts(values []int) {
	sort.Ints(values)
}
