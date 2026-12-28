# SoloPanel

Консольный менеджер одного инстанса **Xray-core** для Debian 12/13. Один статический бинарник `spl`, никаких веб-серверов, баз данных, подписок и учёта трафика. Единственный источник истины для Xray — `/usr/local/etc/xray/config.json`.

## Возможности

- Дашборд: состояние `xray.service`, PID, uptime, RSS, версия ядра, даты `geoip.dat`/`geosite.dat`, список inbound/outbound.
- Старт, стоп и рестарт службы, проверка конфигурации через `xray run -test`, live-логи `journalctl -u xray -f` прямо в TUI.
- Конструктор inbound: VLESS + REALITY + XTLS-Vision, VLESS + XHTTP + REALITY, VLESS + WebSocket + TLS, Shadowsocks 2022.
- Outbound-пресеты Freedom и Blackhole, JSON-редактор любого узла и всего `config.json`.
- Генерация UUID, X25519-пары и ShortId через `xray`; клиентские ссылки `vless://` / `ss://` и ASCII QR-код.
- Менеджер routing: добавление и удаление доменов/`geosite`, IP/`geoip`/CIDR для `direct`, `block` или любого outbound.
- Обновление Xray-core с GitHub с проверкой SHA-256 и тестированием конфигурации новым бинарником **до** замены.
- Обновление geo-баз из Loyalsoldier, v2fly или произвольных URL; новые файлы сначала проверяются Xray, затем устанавливаются.
- Обновление самой панели из GitHub Releases: `spl update-panel`, `spl update-self`, `F5 → s`.
- Интеграция с **UFW**: автоматическое разрешение портов Xray и SSH/22, управляемое включение/выключение.
- Интеграция с **fail2ban**: jails `sshd` и `solopanel-xray`, управляемое включение/выключение.
- Опциональный systemd timer для еженедельного обновления geo-баз; включается/выключается из TUI.
- При любом изменении конфигурации создаётся `/usr/local/etc/xray/config.json.bak`. Перезапуск Xray происходит только после успешной проверки.

## Установка

Требования: Debian 12/13, root, systemd, архитектура `amd64` или `arm64`.

```bash
bash <(curl -Ls https://raw.githubusercontent.com/xZz404/SoloPanel/main/install.sh)
```

Установщик:

1. Ставит `curl`, `unzip`, `openssl`, `ca-certificates`.
2. Скачивает последний Xray-core с GitHub, проверяет SHA-256 и ставит его в `/usr/local/bin/xray`.
3. Устанавливает `xray.service` с лимитами памяти и дескрипторов.
4. Скачивает готовый `spl` из GitHub Releases (или собирает из исходников, если есть Go 1.24+).
5. Если `config.json` отсутствует — создаёт VLESS-REALITY на случайном свободном порту, генерирует ключи и печатает `vless://`-ссылку.
6. Если UFW уже установлен и активен — синхронизирует порты Xray.

Самообновление панели работает и для установленной версии: `spl update-panel` или `F5 → s` в TUI.

Повторный запуск безопасен: существующий `config.json` не перезаписывается, geo-файлы не откатываются на более старые.

### Первый релиз

Установка через одну строку требует опубликованного GitHub Release с файлами:

```text
spl-linux-amd64
spl-linux-arm64
spl-checksums.txt
```

Они собираются workflow `.github/workflows/release.yml` при пуше тега:

```bash
git tag v0.1.1
git push origin v0.1.1
```

## TUI

Запуск:

```bash
spl
```

Навигация: `F1` дашборд, `F2` inbounds, `F3` outbounds, `F4` routing, `F5` обновления, `F6` настройки, `F7` безопасность, `Ctrl+C` выход.

На дашборде: `s` старт, `S` стоп, `r` рестарт, `t` тест конфигурации, `l` live-логи, `j` JSON-редактор, `e` внешний редактор (`$VISUAL`/`$EDITOR`, иначе nano/vim/vi), `g` обновить статус.

В редакторе JSON: `Ctrl+S` проверить и применить, `Esc` назад, `F4` открыть во внешнем редакторе. Внешний редактор получает временную копию; рабочий конфиг перезаписывается только после успешной проверки Xray.

В списках: `a` добавить, `Enter`/`e` редактировать, `d` удалить, `l` ссылка и QR (только inbound), `j` редактор всего `config.json`.

На странице безопасности (`F7`): `u` включить/выключить UFW, `s` синхронизировать порты UFW, `f` включить/выключить fail2ban, `r` обновить состояние.

## CLI

```bash
spl status [--json]
spl link [--tag TAG] [--host HOST] [--qr]
spl update-core [--no-restart] [--quiet]
spl update-geo [--source loyalsoldier|v2fly|custom] [--geoip-url URL] [--geosite-url URL] [--no-restart] [--quiet]
spl update-self [--force] [--quiet]
spl update-panel [--force] [--quiet]
spl security status
spl security enable|disable ufw|fail2ban|all
spl security sync
spl timer enable|disable|status
spl init [--port N] [--host HOST] [--target host:port] [--sni HOST] [--tag TAG] [--force] [--qr]
spl validate
spl version
```

Примеры:

```bash
spl update-geo --quiet
spl update-core --no-restart
spl update-panel
spl security enable all
spl security status
spl status --json
```

Пользовательские URL geo-баз задаются в `F6 → e` или передаются в `spl update-geo`. Для `--source custom` нужны оба URL.

## Интеграция UFW и fail2ban

Оба компонента управляются из `F7` или CLI. Пакеты устанавливаются по требованию через `apt-get`, если их ещё нет; для включения нужны root и доступ к репозиториям Debian.

### UFW

- При включении UFW разрешается `22/tcp`, порты из `sshd -T` (если `sshd` доступен) и все порты Xray inbound из `config.json`.
- Протоколы Xray учитываются: TCP для VLESS/VMess/TLS-транспортов, TCP+UDP для Shadowsocks 2022 и `network: tcp,udp`, UDP для WireGuard/Hysteria.
- Перед включением выставляются `default deny incoming` и `default allow outgoing`.
- Пока UFW активен, любое применение `config.json` через SoloPanel автоматически синхронизирует порты. Устаревшие правила, добавленные SoloPanel ранее, удаляются.
- В `settings.json` хранится список `ufw_managed_ports`, поэтому при очистке удаляются только правила из её списка.
- Выключение UFW останавливает защиту, но сохраняет правила и список портов.
- Если UFW не активен, `spl security sync` всё равно может подготовить правила; они вступят в силу после включения.

### Fail2ban

- Устанавливает `fail2ban` и `python3-systemd`, создаёт:
  - `/etc/fail2ban/filter.d/solopanel-xray.conf`
  - `/etc/fail2ban/jail.d/solopanel.conf`
- Включает jail `sshd` (systemd backend, журнал SSH) и `solopanel-xray`.
- `solopanel-xray` читает отклонённые запросы Xray из journald: строки вида `from <IP>:<port> rejected ...`, которые Xray пишет в stdout/журнал при неверном UUID, пароле Shadowsocks и других отказах.
- Для Xray-jail секция `log` в `config.json` должна направлять access-сообщения в journald. Базовая конфигурация SoloPanel это делает (`log` есть, `access` не задан). Если `log` отсутствует, `access: none` или access направлен в файл, jail не увидит отказы; статус на `F7` и `spl security status` это показывает.
- IP банится штатным banaction fail2ban после превышения `maxretry = 5` за `findtime = 10m`; бан на `1h`.
- Выключение fail2ban останавливает службу и убирает её из автозапуска, но не удаляет файлы jails.

## Файлы и unit-файлы

| Путь | Назначение |
| --- | --- |
| `/usr/local/bin/xray` | Xray-core |
| `/usr/local/bin/spl` | SoloPanel (команда `spl`; также создаётся `solopanel`) |
| `/usr/local/etc/xray/config.json` | единственный рабочий конфиг Xray |
| `/usr/local/etc/xray/config.json.bak` | предыдущая версия конфига |
| `/usr/local/share/xray/` | `geoip.dat`, `geosite.dat` |
| `/var/lib/solopanel/settings.json` | публичный адрес, geo-источник, URL, GitHub repo, список управляемых UFW-портов |
| `xray.service` | Xray с `GOMEMLIMIT`, `MemoryMax` и `LimitNOFILE` |
| `solopanel-geo-update.service` / `.timer` | еженедельное обновление geo (таймер по умолчанию выключен) |
| `/etc/fail2ban/filter.d/solopanel-xray.conf` | фильтр отказов Xray |
| `/etc/fail2ban/jail.d/solopanel.conf` | jails `sshd` и `solopanel-xray` |

Лимиты Xray: `GOMEMLIMIT=128MiB`, `GOGC=50`, `MemoryHigh=192M`, `MemoryMax=256M`, `LimitNOFILE=1000000`. TUI запускается только по команде администратора и в простое не занимает память. Релизный бинарник занимает около 8,5 МБ, RSS TUI на дашборде — около 10 МБ.

## Настройки по умолчанию

Базовый inbound создаётся на случайном свободном порту с `target`/`serverName` `www.cloudflare.com:443`. Если сайт-заглушка не подходит, измените `target` и `serverNames` в JSON-редакторе inbound (или задайте `--target`/`--sni` при `spl init`). `target` должен поддерживать TLS 1.3 и HTTP/2 и не делать редирект.

Публичный адрес для ссылок первоначально определяется через сервисы ipify/ifconfig.me/icanhazip.com и сохраняется в `settings.json`. Его можно изменить в `F6`.

## Разработка

```bash
git clone https://github.com/xZz404/SoloPanel.git
cd SoloPanel
go test ./...
go vet ./...
make build
```

Для локальной проверки без установки в систему:

```bash
export SOLOPANEL_CONFIG="$PWD/dev/config.json"
export SOLOPANEL_XRAY_BIN="/path/to/xray"
export SOLOPANEL_GEO_DIR="/path/to/geo"
export SOLOPANEL_STATE_DIR="$PWD/dev/state"
./spl init --port 24443 --host 203.0.113.10
./spl validate
./spl link --qr
```

Переменные окружения: `SOLOPANEL_CONFIG`, `SOLOPANEL_XRAY_BIN`, `SOLOPANEL_GEO_DIR`, `SOLOPANEL_STATE_DIR`, `SOLOPANEL_MANAGER_BIN`, `SOLOPANEL_SERVICE`, `SOLOPANEL_TIMER`, `SOLOPANEL_UPDATE_SERVICE`.

## Архитектура

```text
cmd/spl/                    точка входа
internal/cli/               CLI-команды и флаги
internal/app/               сценарии: init, apply, link, update, delete, status
internal/config/            lossless JSON-модель config.json, routing, пресеты
internal/share/             vless:// / ss:// и ASCII QR
internal/xray/              вызовы xray: uuid, x25519, version, run -test
internal/system/            systemd, /proc, live-логи
internal/security/          UFW, порты SSH/Xray, fail2ban
internal/updater/           GitHub Releases, SHA-256, установка core/geo/self
internal/state/             settings.json
internal/tui/               tview-интерфейс
packaging/                  эталонные unit-файлы
.github/workflows/          CI и release
```

Конфигурация Xray хранится как JSON с типизированными `inbounds`, `outbounds`, `routing` и сохранением всех неизвестных полей (`dns`, `api`, `policy`, `stats`, дополнительные свойства узлов). Это позволяет редактировать чужой рабочий конфиг без потери настроек.

## Безопасность

- TUI и изменяющие команды требуют прав на запись в `/usr/local/etc/xray`, то есть обычно запускаются от root.
- `config.json` создаётся с правами `0600`; приватные ключи REALITY находятся только в нём.
- Команды запускаются без shell, аргументы не интерполируются.
- Загрузки Xray-core и `spl` проверяются по SHA-256. Geo-файлы и новая конфигурация проверяются Xray до установки/перезапуска.
- Пароль Shadowsocks 2022 и X25519-ключи генерируются криптостойким генератором.
- При включении UFW порт `22/tcp` всегда разрешается до активации firewall; также учитываются порты из `sshd -T`.
- UFW-правила SoloPanel отслеживаются в `settings.json`; при синхронизации удаляются только добавленные панелью устаревшие порты.

## Лицензия

MIT. См. [LICENSE](LICENSE).
