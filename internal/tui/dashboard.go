package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rivo/tview"
)

func (ui *UI) showDashboard() {
	ctx, cancel := context.WithTimeout(ui.ctx, 25*time.Second)
	defer cancel()
	status := ui.svc.Status(ctx)
	cfg, configErr := ui.svc.LoadConfig()
	settings, _ := ui.svc.GetSettings()

	var b strings.Builder
	b.WriteString("[::b]Состояние Xray[-]\n\n")
	if status.ServiceErr != nil {
		fmt.Fprintf(&b, "  Сервис %s: [red]ошибка[-] %s\n", ui.svc.Paths.Service, tview.Escape(status.ServiceErr.Error()))
	} else {
		stateColor := "red"
		if status.Service.Active() {
			stateColor = "green"
		}
		fmt.Fprintf(&b, "  Сервис %s: [%s]%s[-]", ui.svc.Paths.Service, stateColor, status.Service.StateString())
		if status.Service.MainPID > 0 {
			fmt.Fprintf(&b, "  PID %d", status.Service.MainPID)
		}
		if status.Service.Uptime > 0 {
			fmt.Fprintf(&b, "  Uptime %s", formatDuration(status.Service.Uptime))
		}
		if status.Service.RSSBytes > 0 {
			fmt.Fprintf(&b, "  RAM %s", formatBytes(status.Service.RSSBytes))
		}
		b.WriteString("\n")
	}
	if status.VersionErr != nil {
		fmt.Fprintf(&b, "  Ядро: [red]ошибка[-] %s\n", tview.Escape(status.VersionErr.Error()))
	} else {
		fmt.Fprintf(&b, "  Ядро xray-core: [green]%s[-]\n", status.Version)
	}
	fmt.Fprintf(&b, "  geoip.dat: %s\n", formatFileTime(status.GeoIPTime, status.GeoIPErr))
	fmt.Fprintf(&b, "  geosite.dat: %s\n", formatFileTime(status.GeoSiteTime, status.GeoSiteErr))
	if status.TimerErr != nil {
		fmt.Fprintf(&b, "  Автообновление geo: [red]ошибка[-] %s\n", tview.Escape(status.TimerErr.Error()))
	} else {
		timerState := "[red]выключено[-]"
		if status.TimerActive && status.TimerEnabled {
			timerState = "[green]включено[-]"
		} else if status.TimerActive {
			timerState = "[yellow]активно, но не включено в автозапуск[-]"
		}
		fmt.Fprintf(&b, "  Автообновление geo: %s\n", timerState)
	}
	if status.ConfigExists {
		fmt.Fprintf(&b, "  Конфигурация: %s\n", tview.Escape(ui.svc.Paths.ConfigFile))
	} else {
		fmt.Fprintf(&b, "  Конфигурация: [red]не найдена[-] %s\n", tview.Escape(ui.svc.Paths.ConfigFile))
	}
	if settings.PublicHost != "" {
		fmt.Fprintf(&b, "  Публичный адрес: %s\n", tview.Escape(settings.PublicHost))
	}

	b.WriteString("\n[::b]Inbounds и текущие протоколы[-]\n")
	switch {
	case configErr != nil:
		fmt.Fprintf(&b, "  [red]%s[-]\n", tview.Escape(configErr.Error()))
	case len(cfg.Inbounds) == 0:
		b.WriteString("  Inbounds не настроены.\n")
	default:
		for _, inbound := range cfg.Inbounds {
			fmt.Fprintf(&b, "  [cyan]%s[-]  %s  %s  %s/%s\n",
				tview.Escape(inbound.Tag),
				valueOr(inbound.Protocol, "?"),
				listenSummary(inbound.Listen, inbound.Port),
				valueOr(inbound.Network(), "tcp"),
				valueOr(inbound.Security(), "none"),
			)
		}
	}

	b.WriteString("\n[::b]Outbounds[-]\n")
	switch {
	case configErr != nil:
		b.WriteString("  —\n")
	case len(cfg.Outbounds) == 0:
		b.WriteString("  Outbounds не настроены.\n")
	default:
		tags := make([]string, 0, len(cfg.Outbounds))
		for _, outbound := range cfg.Outbounds {
			tags = append(tags, fmt.Sprintf("%s (%s)", outbound.Tag, valueOr(outbound.Protocol, "?")))
		}
		b.WriteString("  " + tview.Escape(strings.Join(tags, ", ")) + "\n")
	}

	b.WriteString("\n[::b]Быстрые действия[-]\n")
	b.WriteString("  [yellow]s[-] старт   [yellow]S[-] стоп   [yellow]r[-] рестарт   [yellow]t[-] тест конфигурации\n")
	b.WriteString("  [yellow]l[-] live-логи   [yellow]j[-] JSON-редактор   [yellow]e[-] внешний редактор   [yellow]g[-] обновить   [yellow]q[-] выход\n")

	body := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true).
		SetText(b.String())
	body.SetBorder(true).SetTitle(title(" Дашборд "))
	ui.setPage(pageDashboard, body, "F2-F6 разделы • g обновить статус • Ctrl+C выход")
}

func (ui *UI) handleDashboardKey(r rune) {
	switch r {
	case 's':
		ui.serviceAction("start")
	case 'S':
		ui.serviceAction("stop")
	case 'r':
		ui.serviceAction("restart")
	case 't':
		ui.testConfig()
	case 'l':
		ui.showLogs()
	case 'j':
		ui.showConfigEditor()
	case 'e':
		ui.externalConfigFromDashboard()
	case 'g':
		ui.showDashboard()
	case 'q':
		ui.app.Stop()
	}
}

func (ui *UI) serviceAction(action string) {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	err := ui.svc.ServiceAction(ctx, action)
	ui.showDashboard()
	if err != nil {
		ui.alert("Сервис xray — ошибка", err.Error())
		return
	}
	labels := map[string]string{
		"start":   "Служба xray запущена.",
		"stop":    "Служба xray остановлена.",
		"restart": "Служба xray перезапущена.",
	}
	ui.alert("Сервис xray", labels[action])
}

func (ui *UI) testConfig() {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	if err := ui.svc.TestCurrentConfig(ctx); err != nil {
		ui.alert("Проверка конфигурации", err.Error())
		return
	}
	ui.alert("Проверка конфигурации", "Конфигурация корректна: xray run -test завершился успешно.")
}

func listenSummary(listen string, port int) string {
	if listen == "" {
		listen = "0.0.0.0"
	}
	return fmt.Sprintf("%s:%d", listen, port)
}

func formatFileTime(value time.Time, err error) string {
	if err != nil || value.IsZero() {
		return "[yellow]нет данных[-]"
	}
	return value.Local().Format("2006-01-02 15:04")
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	d = d.Round(time.Second)
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	minutes := int(d / time.Minute)
	seconds := int((d - time.Duration(minutes)*time.Minute) / time.Second)
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dд", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dч", hours))
	}
	if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dм", minutes))
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%dс", seconds))
	}
	return strings.Join(parts, " ")
}

func formatBytes(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d Б", bytes)
	}
	div, exp := uint64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
