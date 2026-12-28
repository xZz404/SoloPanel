// Package cli implements the non-TUI commands and the entry point dispatcher.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/xZz404/SoloPanel/internal/app"
	"github.com/xZz404/SoloPanel/internal/system"
	"github.com/xZz404/SoloPanel/internal/tui"
	"github.com/xZz404/SoloPanel/internal/updater"
	"github.com/xZz404/SoloPanel/internal/version"
)

const usageText = `SoloPanel — консольный менеджер одного Xray-core

Использование:
  spl                         запустить TUI
  spl tui                     запустить TUI
  spl status [--json]         состояние службы, ядра, geo-баз и таймера
  spl link [--tag TAG] [--host HOST] [--qr]
                              вывести клиентскую ссылку vless:// или ss://
  spl update-core [--no-restart] [--quiet]
                              обновить Xray-core с GitHub
  spl update-geo [--source loyalsoldier|v2fly|custom] [--geoip-url URL]
                 [--geosite-url URL] [--no-restart] [--quiet]
                              обновить geoip.dat и geosite.dat
  spl update-self [--force] [--quiet]
                              обновить сам SoloPanel с GitHub Releases
  spl update-panel [--force] [--quiet]
                              обновить панель SoloPanel (алиас update-self)
  spl security status
  spl security enable|disable ufw|fail2ban|all
  spl security sync
                              управлять UFW и fail2ban
  spl timer enable|disable|status
                              управлять systemd timer автообновления geo
  spl init [--port N] [--host HOST] [--target host:port] [--sni HOST]
           [--tag TAG] [--force] [--qr]
                              создать базовый VLESS-REALITY config.json
  spl validate                проверить config.json через xray run -test
  spl version                 показать версию SoloPanel
  spl help                    показать эту справку
`

// Run executes a CLI command and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runTUI(stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "SoloPanel %s (%s)\n", version.Version, version.Repository)
		return 0
	case "tui":
		return runTUI(stdout, stderr)
	case "status":
		return cmdStatus(args[1:], stdout, stderr)
	case "link":
		return cmdLink(args[1:], stdout, stderr)
	case "update-core":
		return cmdUpdateCore(args[1:], stdout, stderr)
	case "update-geo":
		return cmdUpdateGeo(args[1:], stdout, stderr)
	case "update-self":
		return cmdUpdateSelf(args[1:], stdout, stderr)
	case "update-panel", "self-update":
		return cmdUpdateSelf(args[1:], stdout, stderr)
	case "security":
		return cmdSecurity(args[1:], stdout, stderr)
	case "timer":
		return cmdTimer(args[1:], stdout, stderr)
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "validate":
		return cmdValidate(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "неизвестная команда %q\n\n%s", args[0], usageText)
		return 2
	}
}

func runTUI(stdout, stderr io.Writer) int {
	application, err := app.New(app.DefaultPaths())
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	if err := tui.Run(context.Background(), application); err != nil {
		fmt.Fprintln(stderr, "ошибка TUI:", err)
		return 1
	}
	return 0
}

func newApp() (*app.App, error) {
	return app.New(app.DefaultPaths())
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func parseFlags(set *flag.FlagSet, args []string, stderr io.Writer) (int, bool) {
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		fmt.Fprintln(stderr, "ошибка аргументов:", err)
		return 2, false
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "лишние аргументы: %s\n", strings.Join(set.Args(), " "))
		return 2, false
	}
	return 0, true
}

type statusJSON struct {
	ServiceUnit      string `json:"service_unit"`
	ServiceState     string `json:"service_state"`
	ServiceActive    bool   `json:"service_active"`
	MainPID          int    `json:"main_pid"`
	UptimeSeconds    int64  `json:"uptime_seconds"`
	RSSBytes         uint64 `json:"rss_bytes"`
	XrayVersion      string `json:"xray_version"`
	XrayVersionError string `json:"xray_version_error,omitempty"`
	GeoIP            string `json:"geoip_modtime,omitempty"`
	GeoIPError       string `json:"geoip_error,omitempty"`
	GeoSite          string `json:"geosite_modtime,omitempty"`
	GeoSiteError     string `json:"geosite_error,omitempty"`
	ConfigPath       string `json:"config_path"`
	ConfigExists     bool   `json:"config_exists"`
	Timer            string `json:"timer"`
	TimerActive      bool   `json:"timer_active"`
	TimerEnabled     bool   `json:"timer_enabled"`
	TimerError       string `json:"timer_error,omitempty"`
}

func cmdStatus(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("status", flag.ContinueOnError)
	set.SetOutput(stderr)
	asJSON := set.Bool("json", false, "вывод в JSON")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status := application.Status(ctx)

	if *asJSON {
		payload := statusJSON{
			ServiceUnit:      application.Paths.Service,
			ServiceState:     status.Service.StateString(),
			ServiceActive:    status.Service.Active(),
			MainPID:          status.Service.MainPID,
			UptimeSeconds:    int64(status.Service.Uptime.Seconds()),
			RSSBytes:         status.Service.RSSBytes,
			XrayVersion:      status.Version,
			GeoIP:            formatOptionalTime(status.GeoIPTime, status.GeoIPErr),
			GeoIPError:       errorString(status.GeoIPErr),
			GeoSite:          formatOptionalTime(status.GeoSiteTime, status.GeoSiteErr),
			GeoSiteError:     errorString(status.GeoSiteErr),
			ConfigPath:       application.Paths.ConfigFile,
			ConfigExists:     status.ConfigExists,
			Timer:            application.Paths.TimerName,
			TimerActive:      status.TimerActive,
			TimerEnabled:     status.TimerEnabled,
			XrayVersionError: errorString(status.VersionErr),
			TimerError:       errorString(status.TimerErr),
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(payload); err != nil {
			fmt.Fprintln(stderr, "ошибка:", err)
			return 1
		}
		return 0
	}

	if status.ServiceErr != nil {
		fmt.Fprintf(stdout, "Служба %s: ошибка (%v)\n", application.Paths.Service, status.ServiceErr)
	} else {
		line := fmt.Sprintf("Служба %s: %s", application.Paths.Service, status.Service.StateString())
		if status.Service.MainPID > 0 {
			line += fmt.Sprintf(", PID %d", status.Service.MainPID)
		}
		if status.Service.Uptime > 0 {
			line += ", uptime " + system.HumanDuration(status.Service.Uptime)
		}
		if status.Service.RSSBytes > 0 {
			line += ", RAM " + system.HumanBytes(status.Service.RSSBytes)
		}
		fmt.Fprintln(stdout, line)
	}
	if status.VersionErr != nil {
		fmt.Fprintf(stdout, "Xray-core: ошибка (%v)\n", status.VersionErr)
	} else {
		fmt.Fprintf(stdout, "Xray-core: %s\n", status.Version)
	}
	fmt.Fprintf(stdout, "geoip.dat: %s\n", displayTime(status.GeoIPTime, status.GeoIPErr))
	fmt.Fprintf(stdout, "geosite.dat: %s\n", displayTime(status.GeoSiteTime, status.GeoSiteErr))
	fmt.Fprintf(stdout, "config.json: %s (%s)\n", application.Paths.ConfigFile, map[bool]string{true: "есть", false: "нет"}[status.ConfigExists])
	if status.TimerErr != nil {
		fmt.Fprintf(stdout, "Таймер %s: ошибка (%v)\n", application.Paths.TimerName, status.TimerErr)
	} else {
		state := "выключен"
		if status.TimerActive && status.TimerEnabled {
			state = "активен и включён"
		} else if status.TimerEnabled {
			state = "включён, но не активен"
		}
		fmt.Fprintf(stdout, "Таймер %s: %s\n", application.Paths.TimerName, state)
	}
	return 0
}

func formatOptionalTime(value time.Time, err error) string {
	if err != nil || value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func displayTime(value time.Time, err error) string {
	if err != nil || value.IsZero() {
		return "нет данных"
	}
	return value.Local().Format("2006-01-02 15:04:05 MST")
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func cmdLink(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("link", flag.ContinueOnError)
	set.SetOutput(stderr)
	host := set.String("host", "", "публичный адрес сервера")
	tag := set.String("tag", "", "тег inbound (по умолчанию первый VLESS/SS)")
	qr := set.Bool("qr", false, "показать ASCII QR-код")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	link, node, err := application.LinkForTag(ctx, *tag, *host)
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	fmt.Fprintln(stdout, link)
	if *qr {
		rendered, err := app.RenderQR(link)
		if err != nil {
			fmt.Fprintln(stderr, "ошибка QR:", err)
			return 1
		}
		fmt.Fprint(stdout, rendered)
	}
	_ = node
	return 0
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("init", flag.ContinueOnError)
	set.SetOutput(stderr)
	port := set.Int("port", 0, "порт (0 — выбрать свободный)")
	host := set.String("host", "", "публичный адрес для ссылки")
	target := set.String("target", "", "REALITY target host:port")
	sni := set.String("sni", "", "REALITY serverName")
	tag := set.String("tag", "vless-reality", "тег inbound")
	force := set.Bool("force", false, "перезаписать существующий config.json")
	withQR := set.Bool("qr", false, "показать ASCII QR-код")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := application.Init(ctx, app.InitOptions{
		Port:       *port,
		Host:       *host,
		Target:     *target,
		ServerName: *sni,
		Tag:        *tag,
		Force:      *force,
	})
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Конфигурация создана: %s\n", result.ConfigPath)
	fmt.Fprintf(stdout, "Inbound: %s, порт %d\n", result.Tag, result.Port)
	if result.PublicKey != "" {
		fmt.Fprintf(stdout, "REALITY public key: %s\n", result.PublicKey)
	}
	if result.Host != "" {
		fmt.Fprintf(stdout, "Публичный адрес: %s\n", result.Host)
	}
	if result.Link != "" {
		fmt.Fprintf(stdout, "Ссылка: %s\n", result.Link)
		if *withQR {
			if rendered, err := app.RenderQR(result.Link); err == nil {
				fmt.Fprint(stdout, rendered)
			}
		}
	} else if result.LinkError != nil {
		fmt.Fprintln(stderr, "предупреждение: ссылка не построена:", result.LinkError)
	}
	return 0
}

func cmdValidate(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("validate", flag.ContinueOnError)
	set.SetOutput(stderr)
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := application.TestCurrentConfig(ctx); err != nil {
		fmt.Fprintln(stderr, "конфигурация не прошла проверку:", err)
		return 1
	}
	fmt.Fprintln(stdout, "Конфигурация корректна.")
	return 0
}

func cmdUpdateCore(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("update-core", flag.ContinueOnError)
	set.SetOutput(stderr)
	noRestart := set.Bool("no-restart", false, "не перезапускать xray")
	quiet := set.Bool("quiet", false, "не печатать прогресс")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := signalContext()
	defer cancel()
	progress := progressWriter(stdout, *quiet)
	result, err := application.UpdateCore(ctx, !*noRestart, progress)
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	if !result.Updated {
		fmt.Fprintf(stdout, "Уже установлена последняя версия Xray-core %s.\n", result.Version)
	} else {
		fmt.Fprintf(stdout, "Xray-core обновлён: %s → %s.\n", result.Previous, result.Version)
	}
	if result.Restarted {
		fmt.Fprintln(stdout, "Служба xray перезапущена.")
	}
	if result.RestartErr != nil {
		fmt.Fprintln(stderr, "предупреждение: не удалось перезапустить xray:", result.RestartErr)
		return 1
	}
	return 0
}

func cmdUpdateGeo(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("update-geo", flag.ContinueOnError)
	set.SetOutput(stderr)
	sourceFlag := set.String("source", "", "источник: loyalsoldier, v2fly или custom")
	geoIPFlag := set.String("geoip-url", "", "URL geoip.dat для custom-источника")
	geoSiteFlag := set.String("geosite-url", "", "URL geosite.dat для custom-источника")
	noRestart := set.Bool("no-restart", false, "не перезапускать xray")
	quiet := set.Bool("quiet", false, "не печатать прогресс")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	settings, err := application.GetSettings()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	sourceName := settings.GeoSource
	geoIPURL := settings.GeoIPURL
	geoSiteURL := settings.GeoSiteURL
	if *sourceFlag != "" {
		sourceName = *sourceFlag
	}
	if *geoIPFlag != "" {
		geoIPURL = *geoIPFlag
	}
	if *geoSiteFlag != "" {
		geoSiteURL = *geoSiteFlag
	}
	if (*geoIPFlag != "" || *geoSiteFlag != "") && *sourceFlag == "" {
		sourceName = "custom"
	}
	source, err := updater.ResolveGeoSource(sourceName, geoIPURL, geoSiteURL)
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := signalContext()
	defer cancel()
	progress := progressWriter(stdout, *quiet)
	result, err := application.Updater.UpdateGeo(ctx, source, !*noRestart, progress)
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Geo-базы обновлены: geoip %s, geosite %s (источник %s).\n",
		system.HumanBytes(uint64(result.GeoIPBytes)), system.HumanBytes(uint64(result.GeoSiteBytes)), result.Source)
	if result.Restarted {
		fmt.Fprintln(stdout, "Служба xray перезапущена.")
	}
	if result.RestartErr != nil {
		fmt.Fprintln(stderr, "предупреждение: не удалось перезапустить xray:", result.RestartErr)
		return 1
	}
	return 0
}

func cmdUpdateSelf(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("update-self", flag.ContinueOnError)
	set.SetOutput(stderr)
	force := set.Bool("force", false, "переустановить даже текущую версию")
	quiet := set.Bool("quiet", false, "не печатать прогресс")
	if code, ok := parseFlags(set, args, stderr); !ok {
		return code
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := signalContext()
	defer cancel()
	progress := progressWriter(stdout, *quiet)
	result, err := application.UpdateSelf(ctx, *force, progress)
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	if !result.Updated {
		fmt.Fprintf(stdout, "Уже установлена последняя версия SoloPanel %s.\n", result.Version)
	} else {
		fmt.Fprintf(stdout, "SoloPanel обновлён: %s → %s. Перезапустите spl.\n", result.Previous, result.Version)
	}
	return 0
}

func cmdTimer(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"status"}
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, "использование: spl timer enable|disable|status")
		return 2
	}
	application, err := newApp()
	if err != nil {
		fmt.Fprintln(stderr, "ошибка:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch args[0] {
	case "enable":
		if err := application.SetTimer(ctx, true); err != nil {
			fmt.Fprintln(stderr, "ошибка:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Таймер %s включён.\n", application.Paths.TimerName)
	case "disable":
		if err := application.SetTimer(ctx, false); err != nil {
			fmt.Fprintln(stderr, "ошибка:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Таймер %s выключен.\n", application.Paths.TimerName)
	case "status":
		active, enabled, err := application.System.TimerStatus(ctx, application.Paths.TimerName)
		if err != nil {
			fmt.Fprintln(stderr, "ошибка:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Таймер %s: active=%t enabled=%t\n", application.Paths.TimerName, active, enabled)
	default:
		fmt.Fprintln(stderr, "использование: spl timer enable|disable|status")
		return 2
	}
	return 0
}

func progressWriter(w io.Writer, quiet bool) func(string) {
	if quiet {
		return nil
	}
	return func(message string) {
		fmt.Fprintln(w, message)
	}
}
