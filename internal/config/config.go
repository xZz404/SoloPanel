// Package config provides a lossless, Xray-compatible JSON configuration model.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Config is the top-level Xray configuration.
//
// Known sections are typed for convenient editing. Everything else is kept in
// Extras as raw JSON, so opening and saving a config never silently drops
// fields such as dns, api, policy, stats or observatory.
type Config struct {
	Inbounds  []Node
	Outbounds []Node
	Routing   *Routing
	Log       json.RawMessage
	Extras    map[string]json.RawMessage
}

// Parse decodes an Xray JSON configuration.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("разбор config.json: %w", err)
	}
	return &cfg, nil
}

// Load reads and decodes the configuration file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Bytes renders indented JSON with a trailing newline.
func (c *Config) Bytes() ([]byte, error) {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Clone returns a deep copy.
func (c *Config) Clone() (*Config, error) {
	data, err := c.Bytes()
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *Config) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = Config{}

	if value, ok := raw["inbounds"]; ok {
		if err := json.Unmarshal(value, &c.Inbounds); err != nil {
			return fmt.Errorf("inbounds: %w", err)
		}
		delete(raw, "inbounds")
	}
	if value, ok := raw["outbounds"]; ok {
		if err := json.Unmarshal(value, &c.Outbounds); err != nil {
			return fmt.Errorf("outbounds: %w", err)
		}
		delete(raw, "outbounds")
	}
	if value, ok := raw["routing"]; ok {
		var routing Routing
		if err := json.Unmarshal(value, &routing); err != nil {
			return fmt.Errorf("routing: %w", err)
		}
		c.Routing = &routing
		delete(raw, "routing")
	}
	if value, ok := raw["log"]; ok {
		c.Log = append(json.RawMessage(nil), value...)
		delete(raw, "log")
	}
	if len(raw) > 0 {
		c.Extras = raw
	}
	return nil
}

// MarshalJSON implements json.Marshaler.
func (c Config) MarshalJSON() ([]byte, error) {
	raw := make(map[string]json.RawMessage, len(c.Extras)+4)
	for key, value := range c.Extras {
		raw[key] = value
	}
	if c.Inbounds != nil {
		value, err := json.Marshal(c.Inbounds)
		if err != nil {
			return nil, err
		}
		raw["inbounds"] = value
	}
	if c.Outbounds != nil {
		value, err := json.Marshal(c.Outbounds)
		if err != nil {
			return nil, err
		}
		raw["outbounds"] = value
	}
	if c.Routing != nil {
		value, err := json.Marshal(c.Routing)
		if err != nil {
			return nil, err
		}
		raw["routing"] = value
	}
	if len(c.Log) > 0 {
		raw["log"] = c.Log
	}
	return json.Marshal(raw)
}

// FindInbound returns a pointer to the first inbound with the given tag.
func (c *Config) FindInbound(tag string) (int, *Node) {
	for i := range c.Inbounds {
		if c.Inbounds[i].Tag == tag {
			return i, &c.Inbounds[i]
		}
	}
	return -1, nil
}

// FindOutbound returns a pointer to the first outbound with the given tag.
func (c *Config) FindOutbound(tag string) (int, *Node) {
	for i := range c.Outbounds {
		if c.Outbounds[i].Tag == tag {
			return i, &c.Outbounds[i]
		}
	}
	return -1, nil
}

// AddInbound appends an inbound, rejecting duplicate tags.
func (c *Config) AddInbound(node Node) error {
	if node.Tag == "" {
		return fmt.Errorf("тег inbound обязателен")
	}
	if _, existing := c.FindInbound(node.Tag); existing != nil {
		return fmt.Errorf("inbound с тегом %q уже существует", node.Tag)
	}
	c.Inbounds = append(c.Inbounds, node)
	return nil
}

// AddOutbound appends an outbound, rejecting duplicate tags.
func (c *Config) AddOutbound(node Node) error {
	if node.Tag == "" {
		return fmt.Errorf("тег outbound обязателен")
	}
	if _, existing := c.FindOutbound(node.Tag); existing != nil {
		return fmt.Errorf("outbound с тегом %q уже существует", node.Tag)
	}
	c.Outbounds = append(c.Outbounds, node)
	return nil
}

// RemoveInbound removes and returns true when an inbound was deleted.
func (c *Config) RemoveInbound(tag string) bool {
	index, _ := c.FindInbound(tag)
	if index < 0 {
		return false
	}
	c.Inbounds = append(c.Inbounds[:index], c.Inbounds[index+1:]...)
	return true
}

// RemoveOutbound removes and returns true when an outbound was deleted.
func (c *Config) RemoveOutbound(tag string) bool {
	index, _ := c.FindOutbound(tag)
	if index < 0 {
		return false
	}
	c.Outbounds = append(c.Outbounds[:index], c.Outbounds[index+1:]...)
	return true
}

// UniqueTag returns a tag that is not used by an inbound or outbound.
func (c *Config) UniqueTag(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "node"
	}
	used := make(map[string]struct{}, len(c.Inbounds)+len(c.Outbounds))
	for _, node := range c.Inbounds {
		used[node.Tag] = struct{}{}
	}
	for _, node := range c.Outbounds {
		used[node.Tag] = struct{}{}
	}
	if _, exists := used[base]; !exists {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

// OutboundTags returns all outbound tags in configuration order.
func (c *Config) OutboundTags() []string {
	tags := make([]string, 0, len(c.Outbounds))
	for _, outbound := range c.Outbounds {
		if outbound.Tag != "" {
			tags = append(tags, outbound.Tag)
		}
	}
	return tags
}
