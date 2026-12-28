package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/xZz404/SoloPanel/internal/app"
	"github.com/xZz404/SoloPanel/internal/security"
)

func cmdSecurity(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"status"}
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	switch args[0] {
	case "status":
		if len(args) > 1 {
			fmt.Fprintln(stderr, "использование: spl security status")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		printSecurityStatus(stdout, application.SecurityStatus(ctx))
		return 0
	case "enable", "disable":
		if len(args) != 2 {
			fmt.Fprintf(stderr, "использование: spl security %s ufw|fail2ban|all\n", args[0])
			return 2
		}
		targets, ok := securityTargets(args[1])
		if !ok {
			fmt.Fprintln(stderr, "цель должна быть ufw, fail2ban или all")
			return 2
		}
		ctx, cancel := signalContext()
		defer cancel()
		for _, target := range targets {
			var actionErr error
			if args[0] == "enable" {
				actionErr = enableSecurity(ctx, application, target, stdout)
			} else {
				actionErr = disableSecurity(ctx, application, target, stdout)
			}
			if actionErr != nil {
				fmt.Fprintln(stderr, "ошибка:", actionErr)
				return 1
			}
		}
		return 0
	case "sync":
		if len(args) > 1 {
			fmt.Fprintln(stderr, "использование: spl security sync")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		result, err := application.SyncUFW(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "ошибка:", err)
			return 1
		}
		fmt.Fprintf(stdout, "UFW синхронизирован: %s\n", strings.Join(result.ManagedPorts, ", "))
		if len(result.Removed) > 0 {
			fmt.Fprintf(stdout, "Удалены устаревшие правила: %s\n", strings.Join(result.Removed, ", "))
		}
		if !result.Active {
			fmt.Fprintln(stdout, "UFW сейчас выключен; правила вступят в силу после включения.")
		}
		return 0
	default:
		fmt.Fprintln(stderr, "использование: spl security status|enable|disable|sync")
		return 2
	}
}

func securityTargets(value string) ([]string, bool) {
	switch value {
	case "ufw", "fail2ban":
		return []string{value}, true
	case "all":
		return []string{"ufw", "fail2ban"}, true
	default:
		return nil, false
	}
}

func enableSecurity(ctx context.Context, application *app.App, target string, stdout io.Writer) error {
	switch target {
	case "ufw":
		result, err := application.EnableUFW(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "UFW включён. Управляемые порты: %s\n", strings.Join(result.ManagedPorts, ", "))
	case "fail2ban":
		if err := application.EnableFail2ban(ctx); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Fail2ban включён. Jails: sshd, solopanel-xray.")
		status := application.SecurityStatus(ctx)
		if !status.XrayAccessToJournal {
			fmt.Fprintln(stdout, "Предупреждение: Xray access log не направлен в journald; Xray-jail не увидит отказы.")
		}
	default:
		return fmt.Errorf("неизвестная цель %q", target)
	}
	return nil
}

func disableSecurity(ctx context.Context, application *app.App, target string, stdout io.Writer) error {
	switch target {
	case "ufw":
		if err := application.DisableUFW(ctx); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "UFW выключен. Правила сохранены.")
	case "fail2ban":
		if err := application.DisableFail2ban(ctx); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Fail2ban выключен. Jails и фильтры сохранены.")
	default:
		return fmt.Errorf("неизвестная цель %q", target)
	}
	return nil
}

func printSecurityStatus(w io.Writer, status security.Status) {
	ufwState := "не установлен"
	if status.UFW.Installed {
		if status.UFW.Active {
			ufwState = "установлен, активен"
		} else {
			ufwState = "установлен, выключен"
		}
	}
	fmt.Fprintf(w, "UFW: %s\n", ufwState)
	fmt.Fprintf(w, "  SSH-порты: %s\n", joinSSHPorts(status.UFW.SSHPorts))
	fmt.Fprintf(w, "  Требуются по config.json: %s\n", joinOrDash(status.UFW.DesiredPorts))
	fmt.Fprintf(w, "  Управляются SoloPanel: %s\n", joinOrDash(status.UFW.ManagedPorts))
	if status.UFW.Error != nil {
		fmt.Fprintf(w, "  Ошибка: %v\n", status.UFW.Error)
	}

	fail2banState := "не установлен"
	if status.Fail2ban.Installed {
		if status.Fail2ban.Active {
			fail2banState = "установлен, активен"
		} else {
			fail2banState = "установлен, выключен"
		}
		if status.Fail2ban.Enabled {
			fail2banState += ", автозапуск включён"
		}
	}
	fmt.Fprintf(w, "Fail2ban: %s\n", fail2banState)
	if len(status.Fail2ban.Jails) > 0 {
		fmt.Fprintf(w, "  Jails: %s\n", strings.Join(status.Fail2ban.Jails, ", "))
	}
	if status.XrayAccessToJournal {
		fmt.Fprintln(w, "  Xray access log → journald: да")
	} else {
		fmt.Fprintln(w, "  Xray access log → journald: нет (Xray-jail не увидит отказы)")
	}
	if status.Fail2ban.Error != nil {
		fmt.Fprintf(w, "  Ошибка: %v\n", status.Fail2ban.Error)
	}
}

func joinSSHPorts(ports []int) string {
	if len(ports) == 0 {
		return "—"
	}
	values := make([]string, 0, len(ports))
	for _, port := range ports {
		values = append(values, fmt.Sprintf("%d/tcp", port))
	}
	return strings.Join(values, ", ")
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "—"
	}
	return strings.Join(values, ", ")
}
