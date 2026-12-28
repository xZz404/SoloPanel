package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rivo/tview"

	"github.com/xZz404/SoloPanel/internal/config"
)

type editorState struct {
	scope    string // node or config
	nodeKind string // inbound or outbound
	index    int
	area     *tview.TextArea
	original string
	dirty    bool
}

func (ui *UI) showConfigEditor() {
	data, err := os.ReadFile(ui.svc.Paths.ConfigFile)
	if err != nil {
		ui.alert("config.json", err.Error())
		return
	}
	text := string(data)
	if cfg, parseErr := config.Parse(data); parseErr == nil {
		if pretty, err := cfg.Bytes(); err == nil {
			text = string(pretty)
		}
	}
	ui.showConfigEditorText(text, text)
}

func (ui *UI) showConfigEditorText(text, original string) {
	area := tview.NewTextArea().SetText(text, false).SetWrap(false)
	area.SetBorder(true).SetTitle(title(" config.json — JSON "))
	state := &editorState{scope: "config", area: area, original: original, dirty: text != original}
	area.SetChangedFunc(func() {
		if ui.editor != nil {
			ui.editor.dirty = true
		}
	})
	ui.editor = state
	ui.setPage(pageConfig, area, "Ctrl+S проверить и применить • Esc назад • F4 внешний редактор")
}

func (ui *UI) saveEditor() {
	if ui.editor == nil {
		return
	}
	text := ui.editor.area.GetText()
	ctx, cancel := context.WithTimeout(ui.ctx, 2*time.Minute)
	defer cancel()

	if ui.editor.scope == "config" {
		apply, err := ui.svc.ApplyConfigBytes(ctx, []byte(text), true)
		if err != nil {
			ui.alert("config.json", err.Error())
			return
		}
		ui.showDashboard()
		message := "Конфигурация проверена, сохранена и применена."
		if apply.Backup != "" {
			message += "\nРезервная копия: " + apply.Backup
		}
		if apply.Restarted {
			message += "\nxray перезапущен."
		}
		if apply.RestartErr != nil {
			message += "\n\nКонфигурация сохранена, но перезапуск xray не удался: " + apply.RestartErr.Error()
		}
		if apply.FirewallErr != nil {
			message += "\n\nUFW: " + apply.FirewallErr.Error()
		}
		ui.alert("config.json", message)
		return
	}

	var node config.Node
	if err := json.Unmarshal([]byte(text), &node); err != nil {
		ui.alert("JSON узла", "Некорректный JSON: "+err.Error())
		return
	}
	var applyResult bool
	var err error
	if ui.editor.nodeKind == "inbound" {
		apply, applyErr := ui.svc.ReplaceInbound(ctx, ui.editor.index, node, true)
		err = applyErr
		applyResult = apply.Restarted
		if err == nil {
			ui.showInbounds()
			msg := fmt.Sprintf("Inbound %q сохранён.", node.Tag)
			if apply.Backup != "" {
				msg += "\nРезервная копия: " + apply.Backup
			}
			if apply.RestartErr != nil {
				msg += "\n\nПерезапуск xray не удался: " + apply.RestartErr.Error()
			} else if applyResult {
				msg += "\nxray перезапущен."
			}
			if apply.FirewallErr != nil {
				msg += "\n\nUFW: " + apply.FirewallErr.Error()
			}
			ui.alert("Inbound", msg)
		}
	} else {
		apply, applyErr := ui.svc.ReplaceOutbound(ctx, ui.editor.index, node, true)
		err = applyErr
		applyResult = apply.Restarted
		if err == nil {
			ui.showOutbounds()
			msg := fmt.Sprintf("Outbound %q сохранён.", node.Tag)
			if apply.Backup != "" {
				msg += "\nРезервная копия: " + apply.Backup
			}
			if apply.RestartErr != nil {
				msg += "\n\nПерезапуск xray не удался: " + apply.RestartErr.Error()
			} else if applyResult {
				msg += "\nxray перезапущен."
			}
			if apply.FirewallErr != nil {
				msg += "\n\nUFW: " + apply.FirewallErr.Error()
			}
			ui.alert("Outbound", msg)
		}
	}
	if err != nil {
		ui.alert("Сохранение узла", err.Error())
	}
}

func (ui *UI) exitEditor() {
	if ui.editor == nil {
		return
	}
	if !ui.editor.dirty {
		ui.leaveEditor()
		return
	}
	ui.confirm("Выйти без сохранения?", "Несохранённые изменения будут потеряны.", ui.leaveEditor)
}

func (ui *UI) leaveEditor() {
	if ui.editor == nil {
		return
	}
	if ui.editor.scope == "config" {
		ui.showDashboard()
		return
	}
	ui.showNodeList(ui.editor.nodeKind)
}

func (ui *UI) externalEditCurrent() {
	if ui.editor == nil {
		return
	}
	current := ui.editor.area.GetText()
	path, cleanup, err := writeEditorTemp(current)
	if err != nil {
		ui.alert("Внешний редактор", err.Error())
		return
	}
	defer cleanup()

	var editorErr error
	if !ui.app.Suspend(func() {
		editorErr = runEditor(path)
	}) {
		ui.alert("Внешний редактор", "Не удалось приостановить TUI.")
		return
	}
	if editorErr != nil {
		ui.alert("Внешний редактор", editorErr.Error())
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		ui.alert("Внешний редактор", err.Error())
		return
	}
	updated := string(data)
	if updated == current {
		return
	}
	ui.editor.area.SetText(updated, false)
	ui.editor.dirty = updated != ui.editor.original
	ui.saveEditor()
}

func (ui *UI) externalConfigFromDashboard() {
	data, err := os.ReadFile(ui.svc.Paths.ConfigFile)
	if err != nil {
		ui.alert("Внешний редактор", err.Error())
		return
	}
	original := string(data)
	if cfg, parseErr := config.Parse(data); parseErr == nil {
		if pretty, prettyErr := cfg.Bytes(); prettyErr == nil {
			original = string(pretty)
		}
	}
	path, cleanup, err := writeEditorTemp(original)
	if err != nil {
		ui.alert("Внешний редактор", err.Error())
		return
	}
	defer cleanup()
	var editorErr error
	if !ui.app.Suspend(func() {
		editorErr = runEditor(path)
	}) {
		ui.alert("Внешний редактор", "Не удалось приостановить TUI.")
		return
	}
	if editorErr != nil {
		ui.alert("Внешний редактор", editorErr.Error())
		return
	}
	data, err = os.ReadFile(path)
	if err != nil {
		ui.alert("Внешний редактор", err.Error())
		return
	}
	updated := string(data)
	if updated == original {
		return
	}
	ctx, cancel := context.WithTimeout(ui.ctx, 2*time.Minute)
	defer cancel()
	apply, err := ui.svc.ApplyConfigBytes(ctx, []byte(updated), true)
	if err != nil {
		ui.showConfigEditorText(updated, original)
		ui.alert("config.json не применён", err.Error())
		return
	}
	ui.showDashboard()
	message := "Конфигурация проверена и применена."
	if apply.Restarted {
		message += "\nxray перезапущен."
	}
	if apply.RestartErr != nil {
		message += "\n\nПерезапуск xray не удался: " + apply.RestartErr.Error()
	}
	if apply.FirewallErr != nil {
		message += "\n\nUFW: " + apply.FirewallErr.Error()
	}
	ui.alert("config.json", message)
}

func writeEditorTemp(text string) (string, func(), error) {
	file, err := os.CreateTemp("", "solopanel-edit-*.json")
	if err != nil {
		return "", nil, err
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) }
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		cleanup()
		return "", nil, err
	}
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		cleanup()
		return "", nil, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

func runEditor(path string) error {
	name, args, err := editorCommand()
	if err != nil {
		return err
	}
	command := exec.Command(name, append(args, path)...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func editorCommand() (string, []string, error) {
	for _, env := range []string{"VISUAL", "EDITOR"} {
		value := strings.TrimSpace(os.Getenv(env))
		if value == "" {
			continue
		}
		parts := strings.Fields(value)
		if len(parts) == 0 {
			continue
		}
		if _, err := exec.LookPath(parts[0]); err == nil {
			return parts[0], parts[1:], nil
		}
	}
	for _, candidate := range []string{"nano", "vim", "vi"} {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil, nil
		}
	}
	return "", nil, fmt.Errorf("редактор не найден: установите nano/vim или задайте $EDITOR")
}
