package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/app"
	"github.com/xZz404/SoloPanel/internal/config"
)

func (ui *UI) showInbounds() {
	ui.showNodeList("inbound")
}

func (ui *UI) showOutbounds() {
	ui.showNodeList("outbound")
}

func (ui *UI) showNodeList(kind string) {
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Ошибка конфигурации", err.Error())
		return
	}
	page := pageInbounds
	pageTitle := " Inbounds "
	nodes := cfg.Inbounds
	footer := "a добавить • Enter/e изменить • d удалить • l ссылка/QR • j JSON config • Esc дашборд"
	headers := []string{"Тег", "Протокол", "Адрес", "Транспорт", "Безопасность"}
	if kind == "outbound" {
		page = pageOutbounds
		pageTitle = " Outbounds "
		nodes = cfg.Outbounds
		footer = "a добавить • Enter/e изменить • d удалить • j JSON config • Esc дашборд"
		headers = []string{"Тег", "Протокол", "Транспорт", "Безопасность"}
	}

	table := tview.NewTable().SetBorders(false).SetSeparator(' ')
	table.SetBorder(true).SetTitle(title(pageTitle))
	table.SetFixed(1, 0).SetSelectable(true, false)
	for column, heading := range headers {
		table.SetCell(0, column, tview.NewTableCell(heading).
			SetTextColor(tcell.ColorYellow).
			SetSelectable(false).
			SetExpansion(1))
	}
	if len(nodes) == 0 {
		table.SetCell(1, 0, tview.NewTableCell("Нет узлов. Нажмите a, чтобы добавить.").
			SetSelectable(false).
			SetExpansion(1))
	} else {
		for index, node := range nodes {
			row := index + 1
			table.SetCell(row, 0, tview.NewTableCell(tview.Escape(node.Tag)).SetTextColor(tcell.ColorAqua))
			table.SetCell(row, 1, tview.NewTableCell(tview.Escape(valueOr(node.Protocol, "?"))))
			if kind == "inbound" {
				table.SetCell(row, 2, tview.NewTableCell(listenSummary(node.Listen, node.Port)))
				table.SetCell(row, 3, tview.NewTableCell(tview.Escape(valueOr(node.Network(), "tcp"))))
				table.SetCell(row, 4, tview.NewTableCell(tview.Escape(valueOr(node.Security(), "none"))))
			} else {
				table.SetCell(row, 2, tview.NewTableCell(tview.Escape(valueOr(node.Network(), "—"))))
				table.SetCell(row, 3, tview.NewTableCell(tview.Escape(valueOr(node.Security(), "—"))))
			}
		}
	}
	table.SetSelectedFunc(func(row, _ int) {
		if row > 0 {
			ui.editNodeAt(kind, row-1)
		}
	})
	ui.activeTable = table
	ui.activeKind = kind
	ui.setPage(page, table, footer)
	if len(nodes) > 0 {
		table.Select(1, 0)
	}
}

func (ui *UI) handleNodeListKey(r rune, kind string) {
	switch r {
	case 'a':
		ui.showPresetPicker(kind)
	case 'e':
		if index, ok := ui.selectedNodeIndex(kind); ok {
			ui.editNodeAt(kind, index)
		}
	case 'd':
		ui.deleteSelectedNode(kind)
	case 'l':
		if kind == "outbound" {
			ui.alert("Ссылка", "Клиентские ссылки и QR доступны только для inbounds.")
			return
		}
		ui.linkSelectedInbound()
	case 'j':
		ui.showConfigEditor()
	case 'g':
		ui.showNodeList(kind)
	}
}

func (ui *UI) selectedNodeIndex(kind string) (int, bool) {
	if ui.activeTable == nil {
		return 0, false
	}
	row, _ := ui.activeTable.GetSelection()
	if row < 1 {
		return 0, false
	}
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		return 0, false
	}
	count := len(cfg.Inbounds)
	if kind == "outbound" {
		count = len(cfg.Outbounds)
	}
	index := row - 1
	if index < 0 || index >= count {
		return 0, false
	}
	return index, true
}

func (ui *UI) editNodeAt(kind string, index int) {
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Ошибка конфигурации", err.Error())
		return
	}
	var node config.Node
	if kind == "inbound" {
		if index < 0 || index >= len(cfg.Inbounds) {
			return
		}
		node = cfg.Inbounds[index]
	} else {
		if index < 0 || index >= len(cfg.Outbounds) {
			return
		}
		node = cfg.Outbounds[index]
	}
	data, err := app.NodeJSON(node)
	if err != nil {
		ui.alert("JSON узла", err.Error())
		return
	}
	ui.showNodeEditor(kind, index, string(data))
}

func (ui *UI) deleteSelectedNode(kind string) {
	index, ok := ui.selectedNodeIndex(kind)
	if !ok {
		return
	}
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Ошибка конфигурации", err.Error())
		return
	}
	tag := ""
	if kind == "inbound" {
		tag = cfg.Inbounds[index].Tag
	} else {
		tag = cfg.Outbounds[index].Tag
	}
	ui.confirm("Удалить узел?", fmt.Sprintf("%s %q будет удалён из config.json.", kind, tag), func() {
		ctx, cancel := context.WithTimeout(ui.ctx, 60*time.Second)
		defer cancel()
		var applyErr error
		if kind == "inbound" {
			_, applyErr = ui.svc.DeleteInbound(ctx, index, true)
		} else {
			_, applyErr = ui.svc.DeleteOutbound(ctx, index, true)
		}
		if applyErr != nil {
			ui.alert("Удаление узла", applyErr.Error())
			return
		}
		ui.showNodeList(kind)
		ui.alert("Узел удалён", fmt.Sprintf("%s %q удалён.", kind, tag))
	})
}

type presetInput struct {
	Key    string
	Label  string
	Value  string
	Digits bool
}

func presetInputs(kind, presetID string) []presetInput {
	inputs := []presetInput{{Key: "tag", Label: "Тег", Value: defaultPresetTag(kind, presetID)}}
	if kind == "outbound" {
		return inputs
	}
	inputs = append(inputs, presetInput{Key: "port", Label: "Порт", Value: "443", Digits: true})
	switch presetID {
	case "vless-reality-vision", "vless-xhttp-reality":
		inputs = append(inputs,
			presetInput{Key: "target", Label: "Target (host:port)", Value: app.DefaultTarget},
			presetInput{Key: "server_name", Label: "ServerName (SNI)", Value: app.DefaultServerName},
		)
		if presetID == "vless-xhttp-reality" {
			inputs = append(inputs, presetInput{Key: "path", Label: "XHTTP path", Value: "/solopanel-xhttp"})
		}
	case "vless-ws-tls":
		inputs = append(inputs,
			presetInput{Key: "server_name", Label: "ServerName (SNI)", Value: ""},
			presetInput{Key: "path", Label: "WebSocket path", Value: "/solopanel-ws"},
			presetInput{Key: "cert_file", Label: "certificateFile", Value: ""},
			presetInput{Key: "key_file", Label: "keyFile", Value: ""},
		)
	case "shadowsocks-2022":
		inputs = append(inputs, presetInput{Key: "method", Label: "Метод SS-2022", Value: "2022-blake3-aes-256-gcm"})
	}
	return inputs
}

func defaultPresetTag(kind, presetID string) string {
	if kind == "outbound" {
		switch presetID {
		case "freedom":
			return "direct"
		case "blackhole":
			return "block"
		}
	}
	switch presetID {
	case "vless-reality-vision":
		return "vless-reality"
	case "vless-xhttp-reality":
		return "vless-xhttp"
	case "vless-ws-tls":
		return "vless-ws"
	case "shadowsocks-2022":
		return "ss2022"
	}
	return "node"
}

func (ui *UI) showPresetPicker(kind string) {
	var presets []config.Preset
	titleText := "Добавить inbound"
	if kind == "outbound" {
		presets = config.OutboundPresets
		titleText = "Добавить outbound"
	} else {
		presets = config.InboundPresets
	}
	list := tview.NewList()
	list.ShowSecondaryText(true)
	list.SetBorder(true).SetTitle(title(titleText))
	list.SetBorderPadding(1, 1, 2, 2)
	for _, preset := range presets {
		p := preset
		list.AddItem(p.Title, p.Description, 0, func() {
			ui.closeModal()
			ui.showPresetForm(kind, p)
		})
	}
	ui.addModal(centerPrimitive(list, 78), list)
}

func (ui *UI) showPresetForm(kind string, preset config.Preset) {
	specs := presetInputs(kind, preset.ID)
	form := tview.NewForm().SetItemPadding(1)
	fields := make(map[string]*tview.InputField, len(specs))
	for _, spec := range specs {
		field := tview.NewInputField().
			SetLabel(spec.Label).
			SetLabelWidth(22).
			SetText(spec.Value).
			SetFieldWidth(48)
		if spec.Digits {
			field.SetAcceptanceFunc(tview.InputFieldInteger)
		}
		fields[spec.Key] = field
		form.AddFormItem(field)
	}
	form.AddButton("Создать", func() {
		values := make(map[string]string, len(fields))
		for key, field := range fields {
			values[key] = strings.TrimSpace(field.GetText())
		}
		ui.closeModal()
		ui.createPresetNode(kind, preset, values)
	})
	form.AddButton("Отмена", ui.closeModal)
	ui.modalForm(preset.Title, form, 82)
}

func (ui *UI) createPresetNode(kind string, preset config.Preset, values map[string]string) {
	input := app.PresetInput{
		Tag:        values["tag"],
		Target:     values["target"],
		ServerName: values["server_name"],
		Path:       values["path"],
		CertFile:   values["cert_file"],
		KeyFile:    values["key_file"],
		Method:     values["method"],
	}
	if kind == "inbound" {
		port, err := strconv.Atoi(values["port"])
		if err != nil || port < 1 || port > 65535 {
			ui.alert("Новый узел", "Порт должен быть числом от 1 до 65535.")
			return
		}
		input.Port = port
	}
	ctx, cancel := context.WithTimeout(ui.ctx, 60*time.Second)
	defer cancel()
	node, err := ui.svc.CreateNode(ctx, kind, preset.ID, input)
	if err != nil {
		ui.alert("Новый узел", err.Error())
		return
	}
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Новый узел", err.Error())
		return
	}
	if kind == "inbound" {
		err = cfg.AddInbound(node)
	} else {
		err = cfg.AddOutbound(node)
	}
	if err != nil {
		ui.alert("Новый узел", err.Error())
		return
	}
	apply, err := ui.svc.ApplyConfig(ctx, cfg, true)
	if err != nil {
		ui.alert("Новый узел", err.Error())
		return
	}
	if kind == "inbound" {
		ui.showInbounds()
	} else {
		ui.showOutbounds()
	}
	message := fmt.Sprintf("Узел %q добавлен.", node.Tag)
	if apply.RestartErr != nil {
		message += "\n\nКонфигурация сохранена, но перезапуск xray не удался: " + apply.RestartErr.Error()
	}
	if apply.FirewallErr != nil {
		message += "\n\nUFW: " + apply.FirewallErr.Error()
	}
	ui.alert("Новый узел", message)
}

func (ui *UI) linkSelectedInbound() {
	index, ok := ui.selectedNodeIndex("inbound")
	if !ok {
		return
	}
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Ссылка", err.Error())
		return
	}
	if index < 0 || index >= len(cfg.Inbounds) {
		return
	}
	node := cfg.Inbounds[index]
	if node.Protocol != "vless" && node.Protocol != "shadowsocks" {
		ui.alert("Ссылка", "Ссылки поддерживаются только для VLESS и Shadowsocks.")
		return
	}
	host, err := ui.svc.PublicHost()
	if err != nil {
		ui.alert("Ссылка", err.Error())
		return
	}
	if strings.TrimSpace(host) == "" {
		ui.promptHost(node)
		return
	}
	ui.showLink(node, host)
}

func (ui *UI) promptHost(node config.Node) {
	input := tview.NewInputField().
		SetLabel("Публичный адрес").
		SetLabelWidth(22).
		SetFieldWidth(48).
		SetText("")
	form := tview.NewForm().SetItemPadding(1)
	form.AddFormItem(input)
	form.AddButton("Показать ссылку", func() {
		host := cleanHost(input.GetText())
		if host == "" {
			ui.closeModal()
			ui.alert("Ссылка", "Укажите домен или IP сервера.")
			return
		}
		ui.closeModal()
		settings, err := ui.svc.GetSettings()
		if err != nil {
			ui.alert("Настройки", err.Error())
			return
		}
		settings.PublicHost = host
		if err := ui.svc.SaveSettings(settings); err != nil {
			ui.alert("Настройки", err.Error())
			return
		}
		ui.showLink(node, host)
	})
	form.AddButton("Отмена", ui.closeModal)
	ui.modalForm("Публичный адрес сервера", form, 76)
}

func (ui *UI) showLink(node config.Node, host string) {
	ctx, cancel := context.WithTimeout(ui.ctx, 60*time.Second)
	defer cancel()
	link, err := ui.svc.Link(ctx, node, host)
	if err != nil {
		ui.alert("Ссылка", err.Error())
		return
	}
	qr, qrErr := app.RenderQR(link)
	var b strings.Builder
	b.WriteString("Esc — закрыть. Ссылку можно выделить и скопировать в терминале.\n\n")
	b.WriteString(link)
	b.WriteString("\n\n")
	if qrErr != nil {
		b.WriteString("QR не сгенерирован: " + qrErr.Error())
	} else {
		b.WriteString(qr)
	}
	view := tview.NewTextView().
		SetDynamicColors(false).
		SetScrollable(true).
		SetWrap(false).
		SetText(b.String())
	view.SetBorder(true).SetTitle(title(" Ссылка: " + node.Tag + " "))
	ui.addModal(view, view)
}

func cleanHost(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "http://")
	value = strings.TrimPrefix(value, "https://")
	if index := strings.IndexAny(value, "/ \t\r\n"); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

func (ui *UI) showNodeEditor(kind string, index int, text string) {
	area := tview.NewTextArea().SetText(text, false).SetWrap(false)
	titleText := " Inbound JSON "
	if kind == "outbound" {
		titleText = " Outbound JSON "
	}
	area.SetBorder(true).SetTitle(title(titleText))
	state := &editorState{
		scope:    "node",
		nodeKind: kind,
		index:    index,
		area:     area,
		original: text,
	}
	area.SetChangedFunc(func() {
		if ui.editor != nil {
			ui.editor.dirty = true
		}
	})
	ui.editor = state
	ui.setPage(pageNode, area, "Ctrl+S сохранить и применить • Esc назад • F4 внешний редактор")
}
