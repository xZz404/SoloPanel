// Package tui implements the SoloPanel terminal interface.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/app"
	"github.com/xZz404/SoloPanel/internal/version"
)

const (
	pageDashboard = "dashboard"
	pageInbounds  = "inbounds"
	pageOutbounds = "outbounds"
	pageRouting   = "routing"
	pageUpdates   = "updates"
	pageSettings  = "settings"
	pageSecurity  = "security"
	pageConfig    = "config-edit"
	pageNode      = "node-edit"
	pageLogs      = "logs"
	pageModal     = "modal"
)

// UI owns the tview application and page state.
type UI struct {
	svc         *app.App
	app         *tview.Application
	pages       *tview.Pages
	header      *tview.TextView
	footer      *tview.TextView
	ctx         context.Context
	cancel      context.CancelFunc
	current     string
	pageFocus   tview.Primitive
	modalOpen   bool
	busy        bool
	editor      *editorState
	activeTable *tview.Table
	activeKind  string
	logsCancel  context.CancelFunc
	logsStop    func()
}

// Run starts the TUI.
func Run(ctx context.Context, svc *app.App) error {
	rootCtx, cancel := context.WithCancel(ctx)
	ui := &UI{svc: svc, ctx: rootCtx, cancel: cancel}
	ui.setup()
	ui.showDashboard()
	err := ui.app.Run()
	cancel()
	ui.stopLogs()
	return err
}

func (ui *UI) setup() {
	ui.app = tview.NewApplication()
	ui.pages = tview.NewPages()
	ui.header = tview.NewTextView().SetDynamicColors(true)
	ui.header.SetText(fmt.Sprintf(
		"[black:yellow] SoloPanel %s [white:black]  F1 Дашборд  F2 Inbounds  F3 Outbounds  F4 Routing  F5 Обновления  F6 Настройки  F7 Безопасность  [white:black] Ctrl+C — выход ",
		version.Version,
	))
	ui.footer = tview.NewTextView().SetDynamicColors(true)
	ui.footer.SetText("[gray] Загрузка…")
	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(ui.header, 1, 0, false).
		AddItem(ui.pages, 0, 1, true).
		AddItem(ui.footer, 1, 0, false)
	ui.app.SetInputCapture(ui.handleKey)
	ui.app.SetRoot(root, true).EnableMouse(false)
}

func (ui *UI) setPage(name string, body tview.Primitive, footer string) {
	if ui.current == pageLogs && name != pageLogs {
		ui.stopLogs()
	}
	if name != pageNode && name != pageConfig {
		ui.editor = nil
	}
	ui.pages.RemovePage(name)
	ui.pages.AddPage(name, body, true, true)
	ui.pages.ShowPage(name)
	ui.current = name
	ui.pageFocus = body
	ui.app.SetFocus(body)
	ui.footer.SetText("[gray] " + footer)
}

func (ui *UI) addModal(primitive, focus tview.Primitive) {
	ui.modalOpen = true
	ui.pages.AddPage(pageModal, primitive, true, true)
	ui.pages.ShowPage(pageModal)
	if focus == nil {
		focus = primitive
	}
	ui.app.SetFocus(focus)
}

func (ui *UI) closeModal() {
	if !ui.modalOpen {
		return
	}
	ui.modalOpen = false
	ui.busy = false
	ui.pages.RemovePage(pageModal)
	if ui.current != "" {
		ui.pages.ShowPage(ui.current)
		if ui.pageFocus != nil {
			ui.app.SetFocus(ui.pageFocus)
		}
	}
}

func (ui *UI) alert(title, message string) {
	text := title
	if strings.TrimSpace(message) != "" {
		text += "\n\n" + message
	}
	modal := tview.NewModal().SetText(tview.Escape(text)).
		AddButtons([]string{"OK"}).
		SetDoneFunc(func(_ int, _ string) { ui.closeModal() })
	ui.addModal(modal, modal)
}

func (ui *UI) confirm(title, message string, yes func()) {
	text := title
	if strings.TrimSpace(message) != "" {
		text += "\n\n" + message
	}
	modal := tview.NewModal().SetText(tview.Escape(text)).
		AddButtons([]string{"Да", "Нет"}).
		SetDoneFunc(func(index int, _ string) {
			ui.closeModal()
			if index == 0 && yes != nil {
				yes()
			}
		})
	modal.SetFocus(1)
	ui.addModal(modal, modal)
}

func (ui *UI) showProgress(title, message string) *tview.Modal {
	modal := tview.NewModal().SetText(message)
	modal.SetBorder(true).SetTitle(" " + title + " ")
	ui.addModal(modal, modal)
	ui.busy = true
	return modal
}

// runAsync runs task in a goroutine and keeps a non-dismissible progress modal
// on screen. after is called on the UI goroutine after a successful task.
func (ui *UI) runAsync(title string, task func(context.Context, func(string)) (string, error), after func(string)) {
	progress := ui.showProgress(title, "Подготовка…")
	go func() {
		ctx, cancel := context.WithTimeout(ui.ctx, 15*time.Minute)
		defer cancel()
		message, err := task(ctx, func(update string) {
			ui.app.QueueUpdateDraw(func() {
				progress.SetText(update)
			})
		})
		ui.app.QueueUpdateDraw(func() {
			ui.closeModal()
			if err != nil {
				ui.alert(title+" — ошибка", err.Error())
				return
			}
			if after != nil {
				after(message)
				return
			}
			ui.alert(title, message)
		})
	}()
}

func (ui *UI) stopLogs() {
	if ui.logsCancel != nil {
		ui.logsCancel()
		ui.logsCancel = nil
	}
	if ui.logsStop != nil {
		ui.logsStop()
		ui.logsStop = nil
	}
}

func (ui *UI) handleKey(event *tcell.EventKey) *tcell.EventKey {
	if event == nil {
		return nil
	}
	if event.Key() == tcell.KeyCtrlC {
		ui.app.Stop()
		return nil
	}
	if ui.modalOpen {
		if event.Key() == tcell.KeyEscape && !ui.busy {
			ui.closeModal()
			return nil
		}
		return event
	}
	if ui.editor != nil {
		switch event.Key() {
		case tcell.KeyCtrlS:
			ui.saveEditor()
			return nil
		case tcell.KeyEscape:
			ui.exitEditor()
			return nil
		case tcell.KeyF4:
			ui.externalEditCurrent()
			return nil
		case tcell.KeyF1, tcell.KeyF2, tcell.KeyF3, tcell.KeyF5, tcell.KeyF6, tcell.KeyF7:
			return nil
		}
		return event
	}

	switch event.Key() {
	case tcell.KeyF1:
		ui.showDashboard()
		return nil
	case tcell.KeyF2:
		ui.showInbounds()
		return nil
	case tcell.KeyF3:
		ui.showOutbounds()
		return nil
	case tcell.KeyF4:
		ui.showRouting()
		return nil
	case tcell.KeyF5:
		ui.showUpdates()
		return nil
	case tcell.KeyF6:
		ui.showSettings()
		return nil
	case tcell.KeyF7:
		ui.showSecurity()
		return nil
	case tcell.KeyEscape:
		ui.showDashboard()
		return nil
	}

	switch ui.current {
	case pageDashboard:
		ui.handleDashboardKey(event.Rune())
	case pageInbounds:
		ui.handleNodeListKey(event.Rune(), "inbound")
	case pageOutbounds:
		ui.handleNodeListKey(event.Rune(), "outbound")
	case pageRouting:
		ui.handleRoutingKey(event.Rune())
	case pageUpdates:
		ui.handleUpdatesKey(event.Rune())
	case pageSettings:
		ui.handleSettingsKey(event.Rune())
	case pageSecurity:
		ui.handleSecurityKey(event.Rune())
	}
	return event
}

// modalForm centers a form in a modal page.
func (ui *UI) modalForm(title string, form *tview.Form, width int) {
	if width <= 0 {
		width = 76
	}
	form.SetBorder(true).SetTitle(" " + title + " ")
	form.SetCancelFunc(ui.closeModal)
	vertical := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(form, 0, 2, true).
		AddItem(nil, 0, 1, false)
	horizontal := tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(vertical, width, 0, true).
		AddItem(nil, 0, 1, false)
	ui.addModal(horizontal, form)
}

func title(text string) string {
	return " " + text + " "
}
