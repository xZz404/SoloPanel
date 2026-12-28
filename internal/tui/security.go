package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rivo/tview"
)

func (ui *UI) showSecurity() {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	status := ui.svc.SecurityStatus(ctx)
	var b strings.Builder

	b.WriteString("[::b]UFW[-]\n\n")
	switch {
	case !status.UFW.Installed:
		b.WriteString("  Состояние: [yellow]не установлен[-] (пакет будет установлен при включении)\n")
	case status.UFW.Active:
		b.WriteString("  Состояние: [green]активен[-]\n")
	default:
		b.WriteString("  Состояние: [red]выключен[-]\n")
	}
	if status.UFW.Error != nil {
		fmt.Fprintf(&b, "  Ошибка: [red]%s[-]\n", tview.Escape(status.UFW.Error.Error()))
	}
	fmt.Fprintf(&b, "  Разрешаются всегда: 22/tcp + SSH-порты %s\n", formatPorts(intsToStrings(status.UFW.SSHPorts)))
	fmt.Fprintf(&b, "  Требуются по config.json: %s\n", formatPorts(status.UFW.DesiredPorts))
	fmt.Fprintf(&b, "  Управляются SoloPanel: %s\n", formatPorts(status.UFW.ManagedPorts))
	b.WriteString("  [yellow]u[-] включить/выключить   [yellow]s[-] синхронизировать порты\n")

	b.WriteString("\n[::b]Fail2ban[-]\n\n")
	switch {
	case !status.Fail2ban.Installed:
		b.WriteString("  Состояние: [yellow]не установлен[-] (пакет будет установлен при включении)\n")
	case status.Fail2ban.Active:
		enabled := "не включён в автозапуск"
		if status.Fail2ban.Enabled {
			enabled = "включён в автозапуск"
		}
		fmt.Fprintf(&b, "  Состояние: [green]активен[-], %s\n", enabled)
	default:
		b.WriteString("  Состояние: [red]выключен[-]\n")
	}
	if len(status.Fail2ban.Jails) > 0 {
		fmt.Fprintf(&b, "  Jails: %s\n", tview.Escape(strings.Join(status.Fail2ban.Jails, ", ")))
	}
	if status.Fail2ban.Error != nil {
		fmt.Fprintf(&b, "  Ошибка: [red]%s[-]\n", tview.Escape(status.Fail2ban.Error.Error()))
	}
	b.WriteString("  Jails SoloPanel: sshd и solopanel-xray\n")
	if status.XrayAccessToJournal {
		b.WriteString("  Xray access log → journald: [green]да[-]\n")
	} else {
		b.WriteString("  Xray access log → journald: [yellow]нет[-] (Xray-jail не увидит отказы)\n")
	}
	b.WriteString("  [yellow]f[-] включить/выключить   [yellow]r[-] обновить состояние\n")

	b.WriteString("\n[::b]Как это работает[-]\n\n")
	b.WriteString("  UFW получает порты всех Xray inbound из config.json; при изменении конфигурации активный UFW синхронизируется автоматически.\n")
	b.WriteString("  Fail2ban банит IP после повторов отказов Xray (access log) и неудачных входов SSH.\n")
	b.WriteString("  Выключение UFW/Fail2ban останавливает защиту, но не удаляет правила и конфигурацию.\n")

	body := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true).
		SetText(b.String())
	body.SetBorder(true).SetTitle(title(" Безопасность "))
	ui.setPage(pageSecurity, body, "u UFW вкл/выкл • s синхронизировать порты • f fail2ban вкл/выкл • r обновить • Esc дашборд")
}

func (ui *UI) handleSecurityKey(r rune) {
	switch r {
	case 'u':
		ui.toggleUFW()
	case 'f':
		ui.toggleFail2ban()
	case 's':
		ui.syncUFW()
	case 'r':
		ui.showSecurity()
	}
}

func (ui *UI) toggleUFW() {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	status := ui.svc.SecurityStatus(ctx)
	if status.UFW.Active {
		ui.confirm("Выключить UFW?", "Правила UFW сохранятся, но защита перестанет действовать.", func() {
			ui.runAsync("UFW", func(ctx context.Context, _ func(string)) (string, error) {
				if err := ui.svc.DisableUFW(ctx); err != nil {
					return "", err
				}
				return "UFW выключен. Правила сохранены.", nil
			}, func(message string) {
				ui.showSecurity()
				ui.alert("UFW", message)
			})
		})
		return
	}
	message := "Будут разрешены: " + formatPorts(status.UFW.DesiredPorts) + ".\nПорт 22/tcp разрешается всегда."
	if !status.UFW.Installed {
		message += "\nПакет ufw будет установлен."
	}
	ui.confirm("Включить UFW?", message, func() {
		ui.runAsync("UFW", func(ctx context.Context, _ func(string)) (string, error) {
			result, err := ui.svc.EnableUFW(ctx)
			if err != nil {
				return "", err
			}
			return "UFW включён. Управляемые порты: " + formatPorts(result.ManagedPorts) + ".", nil
		}, func(message string) {
			ui.showSecurity()
			ui.alert("UFW", message)
		})
	})
}

func (ui *UI) toggleFail2ban() {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	status := ui.svc.SecurityStatus(ctx)
	if status.Fail2ban.Active {
		ui.confirm("Выключить Fail2ban?", "Служба fail2ban будет остановлена и убрана из автозапуска. Jails и фильтры сохранятся.", func() {
			ui.runAsync("Fail2ban", func(ctx context.Context, _ func(string)) (string, error) {
				if err := ui.svc.DisableFail2ban(ctx); err != nil {
					return "", err
				}
				return "Fail2ban выключен.", nil
			}, func(message string) {
				ui.showSecurity()
				ui.alert("Fail2ban", message)
			})
		})
		return
	}
	message := "Будут установлены (если отсутствуют) fail2ban и python3-systemd, включены jails sshd и solopanel-xray."
	if !status.XrayAccessToJournal {
		message += "\n\nВнимание: Xray access log не направлен в journald. Xray-jail не увидит отказы."
	}
	ui.confirm("Включить Fail2ban?", message, func() {
		ui.runAsync("Fail2ban", func(ctx context.Context, _ func(string)) (string, error) {
			if err := ui.svc.EnableFail2ban(ctx); err != nil {
				return "", err
			}
			text := "Fail2ban включён. Jails: sshd, solopanel-xray."
			if !status.XrayAccessToJournal {
				text += "\nXray-jail не увидит отказы: access log не направлен в journald."
			}
			return text, nil
		}, func(message string) {
			ui.showSecurity()
			ui.alert("Fail2ban", message)
		})
	})
}

func (ui *UI) syncUFW() {
	ui.runAsync("Синхронизация UFW", func(ctx context.Context, _ func(string)) (string, error) {
		result, err := ui.svc.SyncUFW(ctx)
		if err != nil {
			return "", err
		}
		message := "Порты UFW синхронизированы: " + formatPorts(result.ManagedPorts) + "."
		if len(result.Removed) > 0 {
			message += "\nУдалены устаревшие: " + formatPorts(result.Removed) + "."
		}
		if !result.Active {
			message += "\nUFW сейчас выключен; правила вступят в силу после включения."
		}
		return message, nil
	}, func(message string) {
		ui.showSecurity()
		ui.alert("UFW", message)
	})
}

func formatPorts(ports []string) string {
	if len(ports) == 0 {
		return "—"
	}
	return strings.Join(ports, ", ")
}

func intsToStrings(values []int) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, fmt.Sprintf("%d/tcp", value))
	}
	return result
}
