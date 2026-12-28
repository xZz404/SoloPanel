package tui

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/updater"
)

func (ui *UI) showSettings() {
	settings, err := ui.svc.GetSettings()
	if err != nil {
		ui.alert("Настройки", err.Error())
		return
	}
	var b strings.Builder
	b.WriteString("[::b]Настройки SoloPanel[-]\n\n")
	fmt.Fprintf(&b, "  Публичный адрес: %s\n", valueOr(tview.Escape(settings.PublicHost), "[yellow]не задан (будет определён автоматически)[-]"))
	fmt.Fprintf(&b, "  Источник geo-баз: [cyan]%s[-]\n", valueOr(settings.GeoSource, "loyalsoldier"))
	if settings.GeoSource == "custom" {
		fmt.Fprintf(&b, "    geoip URL:   %s\n", tview.Escape(settings.GeoIPURL))
		fmt.Fprintf(&b, "    geosite URL: %s\n", tview.Escape(settings.GeoSiteURL))
	} else {
		b.WriteString("    пользовательские URL используются только при источнике custom\n")
	}
	fmt.Fprintf(&b, "  GitHub-репозиторий: %s\n", ui.svc.Repository())
	b.WriteString("\n[::b]Пути[-]\n")
	fmt.Fprintf(&b, "  config.json: %s\n", tview.Escape(ui.svc.Paths.ConfigFile))
	fmt.Fprintf(&b, "  xray:        %s\n", tview.Escape(ui.svc.Paths.XrayBinary))
	fmt.Fprintf(&b, "  geo-файлы:   %s\n", tview.Escape(ui.svc.Paths.GeoDir))
	fmt.Fprintf(&b, "  состояние:   %s\n", tview.Escape(ui.svc.Paths.StateFile))
	fmt.Fprintf(&b, "  менеджер:    %s\n", tview.Escape(ui.svc.Paths.ManagerBinary))
	fmt.Fprintf(&b, "  сервис:      %s\n", ui.svc.Paths.Service)
	fmt.Fprintf(&b, "  таймер:      %s\n", ui.svc.Paths.TimerName)

	b.WriteString("\n[::b]Действия[-]\n")
	b.WriteString("  [yellow]e[-] изменить настройки   [yellow]F5[-] обновления   [yellow]Esc[-] дашборд\n")
	body := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true).
		SetText(b.String())
	body.SetBorder(true).SetTitle(title(" Настройки "))
	ui.setPage(pageSettings, body, "e изменить • F5 обновления • Esc дашборд")
}

func (ui *UI) handleSettingsKey(r rune) {
	if r == 'e' {
		ui.showSettingsForm()
	}
}

func (ui *UI) showSettingsForm() {
	settings, err := ui.svc.GetSettings()
	if err != nil {
		ui.alert("Настройки", err.Error())
		return
	}
	host := tview.NewInputField().
		SetLabel("Публичный адрес").
		SetLabelWidth(24).
		SetFieldWidth(52).
		SetText(settings.PublicHost)
	source := tview.NewDropDown()
	source.SetLabel("Источник geo")
	source.SetLabelWidth(24)
	source.SetOptions([]string{"loyalsoldier", "v2fly", "custom"}, nil)
	source.SetCurrentOption(sourceIndex(settings.GeoSource))
	geoIP := tview.NewInputField().
		SetLabel("Custom geoip URL").
		SetLabelWidth(24).
		SetFieldWidth(52).
		SetText(settings.GeoIPURL)
	geoSite := tview.NewInputField().
		SetLabel("Custom geosite URL").
		SetLabelWidth(24).
		SetFieldWidth(52).
		SetText(settings.GeoSiteURL)
	repository := tview.NewInputField().
		SetLabel("GitHub repo").
		SetLabelWidth(24).
		SetFieldWidth(52).
		SetText(ui.svc.Repository())
	form := tview.NewForm().SetItemPadding(1)
	form.AddFormItem(host)
	form.AddFormItem(source)
	form.AddFormItem(geoIP)
	form.AddFormItem(geoSite)
	form.AddFormItem(repository)
	form.AddButton("Сохранить", func() {
		newHost := cleanHost(host.GetText())
		_, geoSource := source.GetCurrentOption()
		geoIPURL := strings.TrimSpace(geoIP.GetText())
		geoSiteURL := strings.TrimSpace(geoSite.GetText())
		repo := strings.TrimSpace(repository.GetText())
		if _, err := updater.ResolveGeoSource(geoSource, geoIPURL, geoSiteURL); err != nil {
			ui.closeModal()
			ui.alert("Настройки", err.Error())
			return
		}
		if repo != "" && !validRepository(repo) {
			ui.closeModal()
			ui.alert("Настройки", "GitHub-репозиторий должен иметь вид owner/repo.")
			return
		}
		updated, err := ui.svc.GetSettings()
		if err != nil {
			ui.closeModal()
			ui.alert("Настройки", err.Error())
			return
		}
		updated.PublicHost = newHost
		updated.GeoSource = geoSource
		updated.GeoIPURL = geoIPURL
		updated.GeoSiteURL = geoSiteURL
		updated.Repository = repo
		if err := ui.svc.SaveSettings(updated); err != nil {
			ui.closeModal()
			ui.alert("Настройки", err.Error())
			return
		}
		ui.closeModal()
		ui.showSettings()
		ui.alert("Настройки", "Настройки сохранены.")
	})
	form.AddButton("Отмена", ui.closeModal)
	ui.modalForm("Настройки SoloPanel", form, 86)
}

func sourceIndex(value string) int {
	switch value {
	case "v2fly":
		return 1
	case "custom":
		return 2
	default:
		return 0
	}
}

func validRepository(value string) bool {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return false
	}
	return strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" &&
		!strings.ContainsAny(value, " \t\r\n")
}
