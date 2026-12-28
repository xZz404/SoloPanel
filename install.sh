#!/usr/bin/env bash
# SoloPanel installer for Debian 12 (Bookworm) and Debian 13 (Trixie).
# Idempotent: existing config.json, geo databases and enabled services are kept.
set -euo pipefail

REPO="${SOLOPANEL_REPO:-xZz404/SoloPanel}"
REF="${SOLOPANEL_REF:-main}"
SPL_VERSION="${SOLOPANEL_VERSION:-}"
XRAY_VERSION="${SOLOPANEL_XRAY_VERSION:-}"

CONFIG_DIR="/usr/local/etc/xray"
CONFIG_FILE="$CONFIG_DIR/config.json"
XRAY_BIN="/usr/local/bin/xray"
GEO_DIR="/usr/local/share/xray"
SPL_BIN="/usr/local/bin/spl"
STATE_DIR="/var/lib/solopanel"

WORK=""
cleanup() {
	if [ -n "$WORK" ] && [ -d "$WORK" ]; then
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT

log() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[!]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31m[ошибка]\033[0m %s\n' "$*" >&2; exit 1; }

require_root() {
	if [ "$(id -u)" -ne 0 ]; then
		die "запустите установщик от root: sudo bash install.sh"
	fi
}

	# shellcheck source=/dev/null
check_os() {
	[ -r /etc/os-release ] && . /etc/os-release
	if [ "${ID:-}" != "debian" ]; then
		warn "скрипт рассчитан на Debian 12/13, обнаружено: ${PRETTY_NAME:-неизвестно}"
		return
	fi
	case "${VERSION_ID:-}" in
		12|13) ;;
		*) warn "скрипт проверен на Debian 12/13, обнаружено: ${VERSION_ID:-неизвестно}" ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
		x86_64|amd64)
			ARCH="amd64"
			XRAY_ARCH="64"
			;;
		aarch64|arm64)
			ARCH="arm64"
			XRAY_ARCH="arm64-v8a"
			;;
		*)
			die "неподдерживаемая архитектура $(uname -m); нужны amd64 или arm64"
			;;
	esac
}

ensure_deps() {
	local missing=()
	command -v curl >/dev/null 2>&1 || missing+=(curl)
	command -v unzip >/dev/null 2>&1 || missing+=(unzip)
	command -v openssl >/dev/null 2>&1 || missing+=(openssl)
	[ -f /etc/ssl/certs/ca-certificates.crt ] || missing+=(ca-certificates)
	if [ "${#missing[@]}" -eq 0 ]; then
		return
	fi
	command -v apt-get >/dev/null 2>&1 || die "для установки зависимостей нужен apt-get"
	log "Установка системных зависимостей: ${missing[*]}"
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -y
	apt-get install -y --no-install-recommends "${missing[@]}"
}

fetch() {
	curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 "$1" -o "$2"
}

sha256_of() {
	sha256sum "$1" | awk '{print $1}'
}

version_ge() {
	[ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n1)" = "$2" ]
}

install_xray() {
	local base="$XRAY_VERSION"
	local asset="Xray-linux-${XRAY_ARCH}.zip"
	local zip="$WORK/$asset"
	local dgst="$WORK/$asset.dgst"
	if [ -z "$base" ]; then
		base="https://github.com/XTLS/Xray-core/releases/latest/download"
	else
		base="https://github.com/XTLS/Xray-core/releases/download/$base"
	fi

	log "Скачивание Xray-core (${asset})"
	fetch "$base/$asset" "$zip" || die "не удалось скачать Xray-core"
	fetch "$base/$asset.dgst" "$dgst" || die "не удалось скачать контрольную сумму Xray-core"
	local expected actual
	expected="$(awk -F= '/^SHA2-256=/{gsub(/[[:space:]]/, "", $2); print $2; exit}' "$dgst")"
	[ "${#expected}" -eq 64 ] || die "некорректный формат .dgst"
	actual="$(sha256_of "$zip")"
	[ "$actual" = "$expected" ] || die "SHA-256 Xray-core не совпадает"

	mkdir -p "$WORK/xray"
	unzip -q "$zip" -d "$WORK/xray"
	[ -x "$WORK/xray/xray" ] || die "в архиве Xray-core нет бинарника xray"
	log "Версия Xray-core: $("$WORK/xray/xray" version | head -n1)"

	# Do not replace a working core if the new binary rejects the current config.
	if [ -f "$CONFIG_FILE" ]; then
		log "Проверка существующего config.json новым Xray-core"
		if ! XRAY_LOCATION_ASSET="$WORK/xray" "$WORK/xray/xray" run -test -c "$CONFIG_FILE" >"$WORK/config-test.log" 2>&1; then
			cat "$WORK/config-test.log" >&2
			die "существующий config.json не прошёл проверку новым Xray-core; установка ядра отменена"
		fi
	fi

	install -d -m 0755 "$(dirname "$XRAY_BIN")" "$GEO_DIR"
	install -d -m 0700 "$CONFIG_DIR"
	if [ -f "$XRAY_BIN" ]; then
		cp -a "$XRAY_BIN" "$XRAY_BIN.bak"
	fi
	install -m 0755 "$WORK/xray/xray" "$XRAY_BIN"

	for geo in geoip.dat geosite.dat; do
		if [ ! -f "$GEO_DIR/$geo" ] || [ "${SOLOPANEL_FORCE_GEO:-0}" = "1" ]; then
			if [ -f "$GEO_DIR/$geo" ]; then
				cp -a "$GEO_DIR/$geo" "$GEO_DIR/$geo.bak"
			fi
			install -m 0644 "$WORK/xray/$geo" "$GEO_DIR/$geo"
		fi
	done
}

build_manager() {
	export PATH="/usr/local/go/bin:$PATH"
	if ! command -v go >/dev/null 2>&1; then
		warn "компилятор Go не найден; сборка SoloPanel из исходников невозможна"
		return 1
	fi
	local go_version
	go_version="$(go version | awk '{print $3}' | sed 's/^go//')"
	if ! version_ge "$go_version" "1.24.0"; then
		warn "для сборки нужен Go 1.24+, установлен $go_version"
		return 1
	fi

	local archive="$WORK/source.tar.gz"
	local source_url
	if [ -n "$SPL_VERSION" ]; then
		source_url="https://github.com/$REPO/archive/refs/tags/$SPL_VERSION.tar.gz"
	else
		source_url="https://github.com/$REPO/archive/refs/heads/$REF.tar.gz"
	fi
	log "Сборка SoloPanel из исходников ($source_url)"
	fetch "$source_url" "$archive" || return 1
	mkdir -p "$WORK/src"
	tar -xzf "$archive" -C "$WORK/src"
	local source_dir
	source_dir="$(find "$WORK/src" -mindepth 1 -maxdepth 1 -type d -print -quit)"
	[ -n "$source_dir" ] || return 1
	local module
	module="$(awk '/^module / {print $2; exit}' "$source_dir/go.mod")"
	[ -n "$module" ] || return 1
	local version_value="${SPL_VERSION:-dev}"
	(
		cd "$source_dir"
		CGO_ENABLED=0 GOCACHE="$WORK/go-cache" go build -trimpath \
			-ldflags "-s -w -X $module/internal/version.Version=$version_value -X $module/internal/version.Repository=$REPO" \
			-o "$WORK/spl" ./cmd/spl
	)
	rm -rf "$WORK/go-cache"
	[ -s "$WORK/spl" ]
}

install_manager() {
	local binary_url checksum_url
	if [ -n "$SPL_VERSION" ]; then
		binary_url="https://github.com/$REPO/releases/download/$SPL_VERSION/spl-linux-$ARCH"
		checksum_url="https://github.com/$REPO/releases/download/$SPL_VERSION/spl-checksums.txt"
	else
		binary_url="https://github.com/$REPO/releases/latest/download/spl-linux-$ARCH"
		checksum_url="https://github.com/$REPO/releases/latest/download/spl-checksums.txt"
	fi

	local downloaded=0
	log "Попытка скачать готовый SoloPanel для linux/$ARCH"
	if fetch "$binary_url" "$WORK/spl" 2>/dev/null; then
		if fetch "$checksum_url" "$WORK/spl-checksums.txt" 2>/dev/null; then
			local expected actual
			expected="$(awk -v asset="spl-linux-$ARCH" '$2 == asset {print $1; exit}' "$WORK/spl-checksums.txt")"
			if [ "${#expected}" -eq 64 ]; then
				actual="$(sha256_of "$WORK/spl")"
				if [ "$actual" = "$expected" ]; then
					downloaded=1
				else
					warn "SHA-256 SoloPanel не совпадает; скачанный файл отброшен"
					rm -f "$WORK/spl"
				fi
			else
				warn "в spl-checksums.txt нет суммы для spl-linux-$ARCH"
				rm -f "$WORK/spl"
			fi
		else
			warn "контрольная сумма SoloPanel недоступна; готовый бинарник не используется"
			rm -f "$WORK/spl"
		fi
	fi
	if [ "$downloaded" -ne 1 ]; then
		if ! build_manager; then
			die "не удалось получить SoloPanel ни из GitHub Releases, ни сборкой из исходников (нужен Go 1.24+)"
		fi
	fi
	install -d -m 0755 "$(dirname "$SPL_BIN")"
	install -m 0755 "$WORK/spl" "$SPL_BIN"
	ln -sfn spl "$(dirname "$SPL_BIN")/solopanel"
}

install_units() {
	mkdir -p /etc/systemd/system
	cat > /etc/systemd/system/xray.service <<'EOF'
[Unit]
Description=Xray Service
Documentation=https://github.com/XTLS/Xray-core
After=network-online.target nss-lookup.target
Wants=network-online.target

[Service]
Type=simple
User=root
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ExecStart=/usr/local/bin/xray run -config /usr/local/etc/xray/config.json
Environment=XRAY_LOCATION_ASSET=/usr/local/share/xray
Environment=GOMEMLIMIT=128MiB
Environment=GOGC=50
Restart=on-failure
RestartPreventExitStatus=23
LimitNPROC=10000
LimitNOFILE=1000000
MemoryAccounting=true
MemoryHigh=192M
MemoryMax=256M
TasksMax=infinity

[Install]
WantedBy=multi-user.target
EOF

	cat > /etc/systemd/system/solopanel-geo-update.service <<'EOF'
[Unit]
Description=SoloPanel: update Xray geo databases
Documentation=https://github.com/xZz404/SoloPanel
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/spl update-geo --quiet
Nice=10
EOF

	cat > /etc/systemd/system/solopanel-geo-update.timer <<'EOF'
[Unit]
Description=SoloPanel: weekly Xray geo database update

[Timer]
OnCalendar=weekly
RandomizedDelaySec=15m
Persistent=true

[Install]
WantedBy=timers.target
EOF
}

detect_public_ip() {
	local ip url
	for url in https://api.ipify.org https://ifconfig.me/ip https://icanhazip.com; do
		ip="$(curl -4 -fsS --max-time 5 "$url" 2>/dev/null | head -n1 | tr -d '[:space:]' || true)"
		if [ -n "$ip" ]; then
			printf '%s' "$ip"
			return 0
		fi
	done
	return 1
}

systemd_available() {
	[ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1
}

main() {
	require_root
	check_os
	detect_arch
	ensure_deps
	WORK="$(mktemp -d /tmp/solopanel-install.XXXXXX)"

	install_xray
	install_manager
	install -d -m 0755 "$STATE_DIR"

	local config_valid=1
	if [ ! -f "$CONFIG_FILE" ]; then
		local host=""
		host="${SOLOPANEL_PUBLIC_HOST:-$(detect_public_ip || true)}"
		log "config.json отсутствует — создаём базовый VLESS-REALITY на свободном порту"
		if [ -n "$host" ]; then
			"$SPL_BIN" init --port 0 --host "$host"
		else
			warn "публичный адрес не определён; ссылка будет построена позже через spl link"
			"$SPL_BIN" init --port 0
		fi
		chmod 0600 "$CONFIG_FILE"
	else
		log "Существующий config.json сохранён: $CONFIG_FILE"
		if ! "$SPL_BIN" validate; then
			config_valid=0
			warn "текущий config.json не прошёл проверку; служба не будет перезапущена"
		fi
	fi

	install_units
	if systemd_available; then
		systemctl daemon-reload
		systemctl enable xray >/dev/null 2>&1 || warn "не удалось включить xray.service"
		if [ "$config_valid" -eq 1 ]; then
			if systemctl is-active --quiet xray; then
				systemctl restart xray || warn "не удалось перезапустить xray.service"
			else
				systemctl start xray || warn "не удалось запустить xray.service"
			fi
			sleep 1
			if ! systemctl is-active --quiet xray; then
				warn "xray.service не активен после запуска; проверьте: journalctl -u xray -n 50"
			fi
		fi
	else
		warn "systemd не запущен: юниты установлены, но служба не запущена"
	fi

	local ufw_state=""
	if command -v ufw >/dev/null 2>&1; then
		ufw_state="$(ufw status 2>/dev/null || true)"
	fi
	if [[ "$ufw_state" == *"Status: active"* ]]; then
		log "Синхронизация портов Xray с UFW"
		"$SPL_BIN" security sync || warn "не удалось синхронизировать порты UFW"
	fi

	local link=""
	if link="$("$SPL_BIN" link 2>/dev/null)"; then
		printf '\n\033[1;32mSoloPanel установлен.\033[0m\n'
		printf 'Команда TUI:   spl\n'
		printf 'Конфигурация:  %s\n' "$CONFIG_FILE"
		printf 'Ссылка:        %s\n' "$link"
	else
		printf '\n\033[1;32mSoloPanel установлен.\033[0m\n'
		printf 'Команда TUI:   spl\n'
		printf 'Конфигурация:  %s\n' "$CONFIG_FILE"
		warn "готовую ссылку не удалось построить; запустите: spl link --host ВАШ_IP"
	fi
	printf 'Автообновление geo-баз: выключено; включите в TUI (F5 -> t) или: spl timer enable\n'
	printf 'Безопасность: UFW и Fail2ban включаются в TUI (F7) или: spl security enable ufw|fail2ban|all\n'
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
	main "$@"
fi
