package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Routing mirrors the routing section while preserving unknown keys.
type Routing struct {
	DomainStrategy string
	Rules          []map[string]any
	Extras         map[string]json.RawMessage
}

// UnmarshalJSON implements json.Unmarshaler.
func (r *Routing) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*r = Routing{}
	if value, ok := raw["domainStrategy"]; ok {
		if err := json.Unmarshal(value, &r.DomainStrategy); err != nil {
			return fmt.Errorf("domainStrategy: %w", err)
		}
		delete(raw, "domainStrategy")
	}
	if value, ok := raw["rules"]; ok {
		var rules []json.RawMessage
		if err := json.Unmarshal(value, &rules); err != nil {
			return fmt.Errorf("rules: %w", err)
		}
		r.Rules = make([]map[string]any, 0, len(rules))
		for i, rawRule := range rules {
			rule, err := decodeMap(rawRule)
			if err != nil {
				return fmt.Errorf("rules[%d]: %w", i, err)
			}
			r.Rules = append(r.Rules, rule)
		}
		delete(raw, "rules")
	}
	if len(raw) > 0 {
		r.Extras = raw
	}
	return nil
}

// MarshalJSON implements json.Marshaler.
func (r Routing) MarshalJSON() ([]byte, error) {
	raw := make(map[string]json.RawMessage, len(r.Extras)+2)
	for key, value := range r.Extras {
		raw[key] = value
	}
	if r.DomainStrategy != "" {
		raw["domainStrategy"], _ = json.Marshal(r.DomainStrategy)
	}
	if r.Rules != nil {
		value, err := json.Marshal(r.Rules)
		if err != nil {
			return nil, err
		}
		raw["rules"] = value
	}
	return json.Marshal(raw)
}

// EnsureRouting creates the routing section if it is absent.
func (c *Config) EnsureRouting() *Routing {
	if c.Routing == nil {
		c.Routing = &Routing{DomainStrategy: "AsIs"}
	}
	if c.Routing.DomainStrategy == "" {
		c.Routing.DomainStrategy = "AsIs"
	}
	return c.Routing
}

// AddRule appends a field rule. At least one domain or IP entry is required.
func (r *Routing) AddRule(outboundTag string, domains, ips []string) error {
	outboundTag = strings.TrimSpace(outboundTag)
	if outboundTag == "" {
		return fmt.Errorf("не указан outboundTag")
	}
	domains = cleanList(domains)
	ips = cleanList(ips)
	if len(domains) == 0 && len(ips) == 0 {
		return fmt.Errorf("укажите хотя бы один домен или IP/CIDR")
	}
	rule := map[string]any{
		"type":        "field",
		"outboundTag": outboundTag,
	}
	if len(domains) > 0 {
		rule["domain"] = toAnySlice(domains)
	}
	if len(ips) > 0 {
		rule["ip"] = toAnySlice(ips)
	}
	r.Rules = append(r.Rules, rule)
	return nil
}

// DeleteRule removes a rule by index.
func (r *Routing) DeleteRule(index int) error {
	if index < 0 || index >= len(r.Rules) {
		return fmt.Errorf("правило %d не найдено", index)
	}
	r.Rules = append(r.Rules[:index], r.Rules[index+1:]...)
	return nil
}

// RuleTarget returns outboundTag or balancerTag.
func RuleTarget(rule map[string]any) string {
	if value, ok := rule["outboundTag"].(string); ok && value != "" {
		return value
	}
	if value, ok := rule["balancerTag"].(string); ok && value != "" {
		return "balancer:" + value
	}
	return ""
}

// RuleDomains returns the domain conditions of a rule.
func RuleDomains(rule map[string]any) []string {
	return anyStrings(rule["domain"])
}

// RuleIPs returns the IP conditions of a rule.
func RuleIPs(rule map[string]any) []string {
	return anyStrings(rule["ip"])
}

func anyStrings(value any) []string {
	switch typed := value.(type) {
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	case []string:
		return append([]string(nil), typed...)
	case string:
		if typed == "" {
			return nil
		}
		return []string{typed}
	default:
		return nil
	}
}

func toAnySlice(values []string) []any {
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}

func cleanList(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
