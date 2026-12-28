package config

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Node is an inbound or outbound entry.
//
// Xray allows a large number of protocol-specific properties. The few fields
// shared by nearly every entry are typed; unknown fields are preserved in
// Extras.
type Node struct {
	Tag            string
	Listen         string
	Port           int
	Protocol       string
	Settings       map[string]any
	StreamSettings map[string]any
	Sniffing       map[string]any
	Extras         map[string]json.RawMessage
}

// UnmarshalJSON implements json.Unmarshaler.
func (n *Node) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*n = Node{}
	if value, ok := raw["tag"]; ok {
		if err := json.Unmarshal(value, &n.Tag); err != nil {
			return fmt.Errorf("tag: %w", err)
		}
		delete(raw, "tag")
	}
	if value, ok := raw["listen"]; ok {
		if err := json.Unmarshal(value, &n.Listen); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		delete(raw, "listen")
	}
	if value, ok := raw["port"]; ok {
		if err := json.Unmarshal(value, &n.Port); err != nil {
			return fmt.Errorf("port: %w", err)
		}
		delete(raw, "port")
	}
	if value, ok := raw["protocol"]; ok {
		if err := json.Unmarshal(value, &n.Protocol); err != nil {
			return fmt.Errorf("protocol: %w", err)
		}
		delete(raw, "protocol")
	}
	for key, target := range map[string]*map[string]any{
		"settings":       &n.Settings,
		"streamSettings": &n.StreamSettings,
		"sniffing":       &n.Sniffing,
	} {
		value, ok := raw[key]
		if !ok {
			continue
		}
		decoded, err := decodeMap(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		*target = decoded
		delete(raw, key)
	}
	if len(raw) > 0 {
		n.Extras = raw
	}
	return nil
}

// MarshalJSON implements json.Marshaler.
func (n Node) MarshalJSON() ([]byte, error) {
	raw := make(map[string]json.RawMessage, len(n.Extras)+7)
	for key, value := range n.Extras {
		raw[key] = value
	}
	put := func(key string, value any, omitEmpty bool) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if omitEmpty && len(data) == 0 {
			return nil
		}
		raw[key] = data
		return nil
	}
	if n.Tag != "" {
		raw["tag"], _ = json.Marshal(n.Tag)
	}
	if n.Listen != "" {
		raw["listen"], _ = json.Marshal(n.Listen)
	}
	if n.Port != 0 {
		raw["port"], _ = json.Marshal(n.Port)
	}
	if n.Protocol != "" {
		raw["protocol"], _ = json.Marshal(n.Protocol)
	}
	if n.Settings != nil {
		if err := put("settings", n.Settings, false); err != nil {
			return nil, err
		}
	}
	if n.StreamSettings != nil {
		if err := put("streamSettings", n.StreamSettings, false); err != nil {
			return nil, err
		}
	}
	if n.Sniffing != nil {
		if err := put("sniffing", n.Sniffing, false); err != nil {
			return nil, err
		}
	}
	return json.Marshal(raw)
}

// Clone returns a deep copy.
func (n Node) Clone() (Node, error) {
	data, err := json.Marshal(n)
	if err != nil {
		return Node{}, err
	}
	var clone Node
	if err := json.Unmarshal(data, &clone); err != nil {
		return Node{}, err
	}
	return clone, nil
}

// Network returns streamSettings.network (for example tcp, ws or xhttp).
func (n Node) Network() string {
	return nestedString(n.StreamSettings, "network")
}

// Security returns streamSettings.security (for example reality or tls).
func (n Node) Security() string {
	return nestedString(n.StreamSettings, "security")
}

// NestedString reads a string from a JSON-like map.
func NestedString(m map[string]any, keys ...string) string {
	var current any = m
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[key]
	}
	value, _ := current.(string)
	return value
}

// NestedMap returns a nested map or nil.
func NestedMap(m map[string]any, keys ...string) map[string]any {
	var current any = m
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	object, _ := current.(map[string]any)
	return object
}

func nestedString(m map[string]any, key string) string {
	value, _ := m[key].(string)
	return value
}

func decodeMap(raw []byte) (map[string]any, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result map[string]any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}
