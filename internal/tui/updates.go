package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/version"
)

func (ui *UI) showUpdates() {
	ctx, cancel := context.WithTimeout(ui.ctx, 25*time.Second)
	defer cancel()
	status := ui.svc.Status(ctx)
	settings, _ := ui.svc.GetSettings()
	source, sourceErr := ui.svc.GeoSource()

	var b strings.Builder
	b.WriteString("[::b]Установленные версии[-]\n\n")
	if status.VersionErr != nil {
		fmt.Fprintf(&b, "  Xray-core: [red]ошибка[-] %s\n", tview.Escape(status.VersionErr.Error()))
	} else {
		fmt.Fprintf(&b, "  Xray-core: [green]%s[-]\n", status.Version)
	}
	if sourceErr != nil {
		fmt.Fprintf(&b, "  Источник geo-баз: [red]ошибка[-] %s\n", tview.Escape(sourceErr.Error()))
	} else {
		fmt.Fprintf(&b, "  Источник geo-баз: [cyan]%s[-]\n", source.Name)
		if source.Name == "custom" {
			fmt.Fprintf(&b, "    geoip:   %s\n", tview.Escape(source.GeoIPURL))
			fmt.Fprintf(&b, "    geosite: %s\n", tview.Escape(source.GeoSiteURL))
		}
	}
	fmt.Fprintf(&b, "  geoip.dat:   %s\n", formatFileTime(status.GeoIPTime, status.GeoIPErr))
	fmt.Fprintf(&b, "  geosite.dat: %s\n", formatFileTime(status.GeoSiteTime, status.GeoSiteErr))
	fmt.Fprintf(&b, "  SoloPanel:   [green]%s[-]\n", version.Version)
	fmt.Fprintf(&b, "  GitHub repo: %s\n", ui.svc.Repository())

	b.WriteString("\n[::b]Автообновление geo-баз[-]\n\n")
	switch {
	case status.TimerErr != nil:
		fmt.Fprintf(&b, "  Таймер: [red]ошибка[-] %s\n", tview.Escape(status.TimerErr.Error()))
	case status.TimerActive && status.TimerEnabled:
		b.WriteString("  Таймер: [green]активен и включён[-]\n")
	case status.TimerEnabled:
		b.WriteString("  Таймер: [yellow]включён, но не активен[-]\n")
	default:
		b.WriteString("  Таймер: [red]выключен[-]\n")
	}
	fmt.Fprintf(&b, "  Юнит: %s\n", ui.svc.Paths.TimerName)
	b.WriteString("  При обновлении базы проверяются конфигурацией, и xray перезапускается только после успешной проверки.\n")

	b.WriteString("\n[::b]Действия[-]\n")
	b.WriteString("  [yellow]c[-] обновить Xray-core с GitHub (XTLS/Xray-core)\n")
	b.WriteString("  [yellow]g[-] обновить geoip.dat и geosite.dat\n")
	b.WriteString("  [yellow]s[-] обновить панель SoloPanel из GitHub Releases\n")
	b.WriteString("  [yellow]t[-] включить/выключить systemd timer\n")
	b.WriteString("  [yellow]r[-] обновить эту страницу   [yellow]F6[-] источники и настройки\n")
	if settings.GeoSource == "custom" {
		b.WriteString("\nПользовательские URL geo-баз задаются на странице F6.\n")
	}

	body := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true).
		SetText(b.String())
	body.SetBorder(true).SetTitle(title(" Обновления и автоматизация "))
	ui.setPage(pageUpdates, body, "c Xray-core • g geo-базы • s SoloPanel • t таймер • r обновить • Esc дашборд")
}

func (ui *UI) handleUpdatesKey(r rune) {
	switch r {
	case 'c':
		ui.confirmUpdateCore()
	case 'g':
		ui.confirmUpdateGeo()
	case 's':
		ui.confirmUpdateSelf()
	case 't':
		ui.toggleTimer()
	case 'r':
		ui.showUpdates()
	}
}

func (ui *UI) confirmUpdateCore() {
	ui.confirm("Обновить Xray-core?",
		"Будет скачан последний релиз XTLS/Xray-core, проверена SHA-256 и текущая конфигурация новым бинарником. После успешной проверки xray будет перезапущен.",
		func() {
			ui.runAsync("Обновление Xray-core", func(ctx context.Context, progress func(string)) (string, error) {
				result, err := ui.svc.UpdateCore(ctx, true, progress)
				if err != nil {
					return "", err
				}
				if !result.Updated {
					return fmt.Sprintf("Уже установлена последняя версия Xray-core %s.", result.Version), nil
				}
				message := fmt.Sprintf("Xray-core обновлён: %s → %s.", valueOr(result.Previous, "?"), result.Version)
				if result.Restarted {
					message += "\nxray перезапущен."
				}
				if result.RestartErr != nil {
					message += "\n\nВнимание: перезапуск xray не удался: " + result.RestartErr.Error()
				}
				return message, nil
			}, func(message string) {
				ui.showUpdates()
				ui.alert("Xray-core", message)
			})
		})
}

func (ui *UI) confirmUpdateGeo() {
	ui.confirm("Обновить geo-базы?",
		"Будут скачаны geoip.dat и geosite.dat, текущий config.json проверен с новыми файлами и только после успешной проверки базы будут заменены. При активной службе xray перезапустится.",
		func() {
			ui.runAsync("Обновление geo-баз", func(ctx context.Context, progress func(string)) (string, error) {
				result, err := ui.svc.UpdateGeo(ctx, true, progress)
				if err != nil {
					return "", err
				}
				message := fmt.Sprintf("Базы обновлены (источник %s): geoip %s, geosite %s.",
					result.Source, formatBytes(uint64(result.GeoIPBytes)), formatBytes(uint64(result.GeoSiteBytes)))
				if result.Restarted {
					message += "\nxray перезапущен."
				}
				if result.RestartErr != nil {
					message += "\n\nВнимание: перезапуск xray не удался: " + result.RestartErr.Error()
				}
				return message, nil
			}, func(message string) {
				ui.showUpdates()
				ui.alert("Geo-базы", message)
			})
		})
}

func (ui *UI) confirmUpdateSelf() {
	ui.confirm("Обновить панель SoloPanel?",
		"Будет скачан последний релиз SoloPanel для этой архитектуры. Запущенный процесс продолжит работать на старой версии до перезапуска spl.",
		func() {
			ui.runAsync("Обновление панели SoloPanel", func(ctx context.Context, progress func(string)) (string, error) {
				result, err := ui.svc.UpdateSelf(ctx, false, progress)
				if err != nil {
					return "", err
				}
				if !result.Updated {
					return fmt.Sprintf("Уже установлена последняя версия SoloPanel %s.", result.Version), nil
				}
				message := fmt.Sprintf("SoloPanel обновлён: %s → %s.\nПерезапустите spl, чтобы использовать новую версию.", valueOr(result.Previous, "?"), result.Version)
				return message, nil
			}, func(message string) {
				ui.showUpdates()
				ui.alert("SoloPanel", message)
			})
		})
}

func (ui *UI) toggleTimer() {
	ctx, cancel := context.WithTimeout(ui.ctx, 30*time.Second)
	defer cancel()
	active, enabled, err := ui.svc.System.TimerStatus(ctx, ui.svc.Paths.TimerName)
	if err != nil {
		ui.alert("Таймер", err.Error())
		return
	}
	enable := !(active && enabled)
	if err := ui.svc.SetTimer(ctx, enable); err != nil {
		ui.alert("Таймер", err.Error())
		return
	}
	ui.showUpdates()
	if enable {
		ui.alert("Таймер", "Таймер автообновления geo-баз включён.")
	} else {
		ui.alert("Таймер", "Таймер автообновления geo-баз выключен.")
	}
}
