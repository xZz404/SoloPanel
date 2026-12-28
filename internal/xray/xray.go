// Package xray wraps the Xray-core command line without invoking a shell.
package xray

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Client invokes the configured xray binary.
type Client struct {
	Bin string
}

// New returns a client for bin.
func New(bin string) *Client {
	return &Client{Bin: bin}
}

// CommandError includes the output of a failed command.
type CommandError struct {
	Args   []string
	Output string
	Err    error
}

func (e *CommandError) Error() string {
	output := strings.TrimSpace(e.Output)
	if output == "" {
		return fmt.Sprintf("xray %s: %v", strings.Join(e.Args, " "), e.Err)
	}
	if len(output) > 4000 {
		output = output[:4000] + "…"
	}
	return fmt.Sprintf("xray %s: %v\n%s", strings.Join(e.Args, " "), e.Err, output)
}

// Unwrap exposes the underlying process error.
func (e *CommandError) Unwrap() error { return e.Err }

// Run executes xray with args and returns combined output.
func (c *Client) Run(ctx context.Context, args ...string) (string, error) {
	return runWithEnv(ctx, c.Bin, nil, args...)
}

func runWithEnv(ctx context.Context, bin string, env []string, args ...string) (string, error) {
	if bin == "" {
		return "", errors.New("не задан путь к xray")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		output := stdout.String()
		if stderr.Len() > 0 {
			if output != "" && !strings.HasSuffix(output, "\n") {
				output += "\n"
			}
			output += stderr.String()
		}
		return output, &CommandError{Args: args, Output: output, Err: err}
	}
	output := stdout.String()
	if stderr.Len() > 0 {
		if output != "" && !strings.HasSuffix(output, "\n") {
			output += "\n"
		}
		output += stderr.String()
	}
	return output, nil
}

// Version returns the installed Xray-core version.
func (c *Client) Version(ctx context.Context) (string, error) {
	output, err := c.Run(ctx, "version")
	if err != nil {
		return "", err
	}
	return ParseVersion(output)
}

// ParseVersion extracts the version token from `xray version` output.
func ParseVersion(output string) (string, error) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.EqualFold(fields[0], "Xray") {
			return strings.TrimSpace(fields[1]), nil
		}
	}
	return "", fmt.Errorf("не удалось определить версию xray из вывода: %q", strings.TrimSpace(output))
}

// UUID generates a UUIDv4 with xray itself.
func (c *Client) UUID(ctx context.Context) (string, error) {
	output, err := c.Run(ctx, "uuid")
	if err != nil {
		return "", err
	}
	uuid := strings.TrimSpace(output)
	if uuid == "" || strings.ContainsAny(uuid, " \t\r\n") {
		return "", fmt.Errorf("некорректный ответ xray uuid: %q", output)
	}
	return uuid, nil
}

// Keys is an X25519 key pair.
type Keys struct {
	Private string
	Public  string
}

// X25519 generates a REALITY key pair.
func (c *Client) X25519(ctx context.Context) (Keys, error) {
	output, err := c.Run(ctx, "x25519")
	if err != nil {
		return Keys{}, err
	}
	return ParseX25519(output)
}

// PublicKey derives the public key from a private key with xray.
func (c *Client) PublicKey(ctx context.Context, privateKey string) (string, error) {
	output, err := c.Run(ctx, "x25519", "-i", privateKey)
	if err != nil {
		return "", err
	}
	keys, err := ParseX25519(output)
	if err != nil {
		return "", err
	}
	return keys.Public, nil
}

// ParseX25519 understands both the old ("Public key:") and the current
// ("Password (PublicKey):") labels.
func ParseX25519(output string) (Keys, error) {
	var keys Keys
	for _, line := range strings.Split(output, "\n") {
		label, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		label = strings.ToLower(strings.TrimSpace(label))
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		switch {
		case strings.Contains(label, "private"):
			keys.Private = value
		case strings.Contains(label, "public"), strings.Contains(label, "password"):
			keys.Public = value
		}
	}
	if keys.Private == "" || keys.Public == "" {
		return Keys{}, fmt.Errorf("не удалось разобрать пару ключей xray x25519: %q", strings.TrimSpace(output))
	}
	return keys, nil
}

// TestConfig validates a config file with `xray run -test`.
func (c *Client) TestConfig(ctx context.Context, configPath, assetDir string) error {
	return TestConfigWithBinary(ctx, c.Bin, configPath, assetDir)
}

// TestConfigWithBinary validates a config using an arbitrary xray binary. It is
// used to test a downloaded core before replacing the installed one.
func TestConfigWithBinary(ctx context.Context, bin, configPath, assetDir string) error {
	env := envForAssets(assetDir)
	_, err := runWithEnv(ctx, bin, env, "run", "-test", "-c", configPath)
	if err != nil {
		return err
	}
	return nil
}

// VersionWithBinary returns the version of an arbitrary xray binary.
func VersionWithBinary(ctx context.Context, bin string) (string, error) {
	output, err := runWithEnv(ctx, bin, nil, "version")
	if err != nil {
		return "", err
	}
	return ParseVersion(output)
}

func envForAssets(assetDir string) []string {
	if strings.TrimSpace(assetDir) == "" {
		return nil
	}
	return []string{"XRAY_LOCATION_ASSET=" + assetDir}
}

// ShortID returns a random REALITY short ID (same shape as `openssl rand -hex 8`).
func ShortID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// ShadowsocksKey returns a base64 key of the correct length for a
// Shadowsocks-2022 method.
func ShadowsocksKey(method string) (string, error) {
	size := 0
	switch method {
	case "2022-blake3-aes-128-gcm":
		size = 16
	case "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
		size = 32
	default:
		return "", fmt.Errorf("неизвестный метод Shadowsocks 2022 %q", method)
	}
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf), nil
}

// ParsePID is a tiny helper used by tests and callers that read systemd output.
func ParsePID(value string) (int, error) {
	pid, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || pid < 0 {
		return 0, fmt.Errorf("некорректный PID %q", value)
	}
	return pid, nil
}
