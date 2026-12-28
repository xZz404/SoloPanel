package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/config"
)

func (ui *UI) showRouting() {
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Ошибка конфигурации", err.Error())
		return
	}
	table := tview.NewTable().SetBorders(false).SetSeparator(' ')
	table.SetBorder(true).SetTitle(title(" Routing "))
	table.SetFixed(1, 0).SetSelectable(true, false)
	for column, heading := range []string{"#", "Outbound", "Домены", "IP / CIDR"} {
		table.SetCell(0, column, tview.NewTableCell(heading).
			SetTextColor(tcell.ColorYellow).
			SetSelectable(false).
			SetExpansion(1))
	}
	rules := []map[string]any(nil)
	if cfg.Routing != nil {
		rules = cfg.Routing.Rules
	}
	if len(rules) == 0 {
		table.SetCell(1, 0, tview.NewTableCell("Правил нет. Нажмите a, чтобы добавить.").
			SetSelectable(false).
			SetExpansion(1))
	} else {
		for index, rule := range rules {
			row := index + 1
			table.SetCell(row, 0, tview.NewTableCell(fmt.Sprintf("%d", index+1)))
			table.SetCell(row, 1, tview.NewTableCell(tview.Escape(valueOr(config.RuleTarget(rule), "—"))))
			table.SetCell(row, 2, tview.NewTableCell(tview.Escape(truncate(strings.Join(config.RuleDomains(rule), ", "), 60))))
			table.SetCell(row, 3, tview.NewTableCell(tview.Escape(truncate(strings.Join(config.RuleIPs(rule), ", "), 60))))
		}
	}
	ui.activeTable = table
	ui.activeKind = "routing"
	ui.setPage(pageRouting, table, "a добавить правило • d удалить • j JSON config • g обновить • Esc дашборд")
	if len(rules) > 0 {
		table.Select(1, 0)
	}
}

func (ui *UI) handleRoutingKey(r rune) {
	switch r {
	case 'a':
		ui.showRuleForm()
	case 'd':
		ui.deleteSelectedRule()
	case 'j':
		ui.showConfigEditor()
	case 'g':
		ui.showRouting()
	}
}

func (ui *UI) showRuleForm() {
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Routing", err.Error())
		return
	}
	tags := cfg.OutboundTags()
	if len(tags) == 0 {
		ui.alert("Routing", "Сначала добавьте хотя бы один outbound.")
		return
	}
	initial := 0
	for i, tag := range tags {
		if tag == "direct" {
			initial = i
			break
		}
	}
	dropdown := tview.NewDropDown()
	dropdown.SetLabel("Outbound")
	dropdown.SetLabelWidth(20)
	dropdown.SetOptions(tags, nil)
	dropdown.SetCurrentOption(initial)
	domains := tview.NewInputField().
		SetLabel("Домены").
		SetLabelWidth(20).
		SetFieldWidth(54).
		SetText("")
	ips := tview.NewInputField().
		SetLabel("IP / CIDR").
		SetLabelWidth(20).
		SetFieldWidth(54).
		SetText("")
	form := tview.NewForm().SetItemPadding(1)
	form.AddFormItem(dropdown)
	form.AddFormItem(domains)
	form.AddFormItem(ips)
	form.AddButton("Добавить", func() {
		_, tag := dropdown.GetCurrentOption()
		domainList := splitFields(domains.GetText())
		ipList := splitFields(ips.GetText())
		ui.closeModal()
		if len(domainList) == 0 && len(ipList) == 0 {
			ui.alert("Новое правило", "Укажите хотя бы один домен или IP/CIDR.")
			return
		}
		ctx, cancel := context.WithTimeout(ui.ctx, 60*time.Second)
		defer cancel()
		apply, err := ui.svc.AddRule(ctx, tag, domainList, ipList, true)
		if err != nil {
			ui.alert("Новое правило", err.Error())
			return
		}
		ui.showRouting()
		message := "Правило добавлено."
		if apply.RestartErr != nil {
			message += "\n\nПравило сохранено, но перезапуск xray не удался: " + apply.RestartErr.Error()
		}
		if apply.FirewallErr != nil {
			message += "\n\nUFW: " + apply.FirewallErr.Error()
		}
		ui.alert("Routing", message)
	})
	form.AddButton("Отмена", ui.closeModal)
	ui.modalForm("Новое правило routing", form, 86)
}

func (ui *UI) deleteSelectedRule() {
	if ui.activeTable == nil {
		return
	}
	row, _ := ui.activeTable.GetSelection()
	if row < 1 {
		return
	}
	index := row - 1
	cfg, err := ui.svc.LoadConfig()
	if err != nil {
		ui.alert("Routing", err.Error())
		return
	}
	if cfg.Routing == nil || index < 0 || index >= len(cfg.Routing.Rules) {
		return
	}
	rule := cfg.Routing.Rules[index]
	message := fmt.Sprintf("Правило #%d → %s будет удалено.\nДомены: %s\nIP: %s",
		index+1,
		valueOr(config.RuleTarget(rule), "—"),
		valueOr(strings.Join(config.RuleDomains(rule), ", "), "—"),
		valueOr(strings.Join(config.RuleIPs(rule), ", "), "—"),
	)
	ui.confirm("Удалить правило?", message, func() {
		ctx, cancel := context.WithTimeout(ui.ctx, 60*time.Second)
		defer cancel()
		apply, err := ui.svc.DeleteRule(ctx, index, true)
		if err != nil {
			ui.alert("Удаление правила", err.Error())
			return
		}
		ui.showRouting()
		text := "Правило удалено."
		if apply.RestartErr != nil {
			text += "\n\nПравило удалено, но перезапуск xray не удался: " + apply.RestartErr.Error()
		}
		if apply.FirewallErr != nil {
			text += "\n\nUFW: " + apply.FirewallErr.Error()
		}
		ui.alert("Routing", text)
	})
}

func splitFields(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	})
}
