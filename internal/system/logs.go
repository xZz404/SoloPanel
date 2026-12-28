package system

import (
	"bufio"
	"context"
	"io"
	"os/exec"
)

// StartLogs starts journalctl -f and streams each line to onLine. The returned
// stop function terminates the follower. The context also cancels it.
func (m *Manager) StartLogs(ctx context.Context, service string, onLine func(string)) (func(), error) {
	bin := m.Journalctl
	if bin == "" {
		bin = "journalctl"
	}
	reader, writer := io.Pipe()
	cmd := exec.CommandContext(ctx, bin, m.LogsArgs(service)...)
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err := cmd.Start(); err != nil {
		reader.Close()
		writer.Close()
		return nil, err
	}
	go func() {
		defer reader.Close()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			if onLine != nil {
				onLine(scanner.Text())
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
		writer.Close()
	}()
	stop := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return stop, nil
}
