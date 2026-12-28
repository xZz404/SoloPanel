package tui

import (
	"context"
	"strings"
	"time"

	"github.com/rivo/tview"
)

func (ui *UI) showLogs() {
	ui.stopLogs()
	view := tview.NewTextView().
		SetDynamicColors(false).
		SetScrollable(true).
		SetWrap(false).
		SetText("Ожидание журнала systemd…")
	view.SetBorder(true).SetTitle(title(" journalctl -u " + ui.svc.Paths.Service + " -f "))

	logCtx, cancel := context.WithCancel(ui.ctx)
	lines := make(chan string, 1024)
	stop, err := ui.svc.System.StartLogs(logCtx, ui.svc.Paths.Service, func(line string) {
		select {
		case lines <- line:
		default:
		}
	})
	if err != nil {
		cancel()
		ui.alert("Live-логи", err.Error())
		return
	}
	ui.logsCancel = cancel
	ui.logsStop = stop
	ui.setPage(pageLogs, view, "Esc — назад на дашборд • Ctrl+C — выход")
	go ui.consumeLogs(logCtx, lines, view)
}

func (ui *UI) consumeLogs(ctx context.Context, lines <-chan string, view *tview.TextView) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	buffer := make([]string, 0, 600)
	for {
		select {
		case <-ctx.Done():
			return
		case line := <-lines:
			buffer = append(buffer, line)
			if len(buffer) > 500 {
				buffer = buffer[len(buffer)-500:]
			}
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			snapshot := strings.Join(buffer, "\n")
			ui.app.QueueUpdateDraw(func() {
				view.SetText(snapshot)
				view.ScrollToEnd()
			})
		}
	}
}
