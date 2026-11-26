# Backyard Routing — Routing Agent

Go-агент для Remnawave Node **2.8.0** / Xray **26.6.27**: native gRPC, desired state и восстановление динамических VLESS outbound.

Backend: https://github.com/Rowolfs/routing-panel

## Подключение к центральной Panel

На каждой RunNode с Remnawave Node 2.8.0 / Xray 26.6.27 и host network:

1. В Backyard Panel → Ноды → нужная RunNode → «Подключить Agent» скачайте JSON настроек и перенесите на этот сервер с правами 0600.
2. Клонируйте приватный репозиторий и выполняйте команды из его каталога от пользователя с доступом к Docker:

```sh
sh scripts/export-remnawave-credentials.sh .secrets remnawave-node
sh scripts/export-probe-runtime.sh remnawave-node .runtime
sh scripts/enroll.sh /secure/path/backyard-agent.json
docker compose up -d --build --wait
```

После установки удалите перенесённый JSON; рабочий токен находится в .secrets/agent-token. enrollment задаёт NODE_ID, PANEL_URL=https://... и UID/GID в .env, сохраняя остальные настройки. Не используйте один каталог с ownership разных нод. Для перевыпуска токена повторите enroll и docker compose up -d --build --wait. Секреты/журналы не удаляйте.

Agent сам получает desired state и диагностические команды по HTTPS. Нужен исходящий TCP/443 к Panel, входящие порты Agent открывать не нужно. TLS сертификат/hostname проверяются; частный CA можно добавить файлом .secrets/control-ca.crt и CONTROL_CA_FILE=/run/secrets/control-ca.crt в .env. Не отключайте проверку TLS. Служебный SOCKS/PROBE создаются автоматически. После пересоздания Remnawave Node повторите экспорт credentials; после обновления — также runtime.

Проверка: curl -fsS http://127.0.0.1:18081/healthz; docker compose logs --tail=100 agent. Доступность Xray и результат reconciliation смотрите в Panel. См. [контракт remote-agents](rules/api/remote-agents.md).

## Локальный запуск на одной RunNode

```sh
cp .env.example .env
# Установить NODE_ID из Remnawave Nodes API — это UUID ноды, не пользователя.
sh scripts/export-remnawave-credentials.sh .secrets remnawave-node
sh scripts/export-probe-runtime.sh remnawave-node .runtime
docker compose up -d --build --wait
```

Сначала запустите Backend/БД. Agent API слушает `127.0.0.1:18081`, Backend по умолчанию `127.0.0.1:18080`. Оба Compose-проекта работают на одном Linux-хосте. Host network необходим для abstract Unix sockets существующей Node. Docker socket не монтируется.

`NODE_ID`, `PANEL_URL`, `STATE_FILE`, `REMNAWAVE_CREDENTIALS_FILE`, `AGENT_TOKEN_FILE` задают identity и источники данных. Директория `.state` создаётся экспортирующим скриптом и принадлежит UID из Compose. Секреты и журнал не входят в Git.

Runtime credentials читаются из `/run/s6/container_environment` внутри Node отдельным скриптом на хосте. После пересоздания контейнера Node повторите экспорт: имена сокетов и токен могут измениться. После рестарта только Xray это обычно не требуется. Credentials file перечитывается при gRPC reconnect; сам агент перезапускать не нужно.

## Поведение

- Каждые 5s агент получает полный desired state и отправляет отчёт; отдельно каждые 5s выполняет reconciliation.
- Принятая ревизия сохраняется атомарно с fsync; устаревшие/конфликтующие ревизии отклоняются.
- Перед Add записывается ownership receipt. Проверяются namespace тега, все selectors, отсутствие override/пересечения и конфликтов со статическими тегами.
- После Add сверяется runtime hash. Неоднозначный ответ RPC не приводит к слепому rollback: сначала проверяется реальный inventory.
- Remove допускается только для journaled тега с совпадающим runtime hash. Теги статического профиля и неизвестные outbound защищены.
- Без Backend продолжает действовать последняя принятая ревизия. После рестарта Xray outbound восстанавливаются из журнала. Потеря журнала требует ручной сверки; агент не присваивает себе неизвестные теги.
- Изменение selectors блокирует небезопасное назначение и снимает принадлежащий Backyard outbound; исправление desired routing позволяет восстановление.

Журнал содержит VLESS credential: каталог `.state` — 0700, файл — 0600. Не удаляйте и не коммитьте его. Сохраняйте в защищённом backup вместе с operational ownership.

## API

- `GET /healthz` — процесс, без авторизации.
- `GET /v1/discovery` — разрешённая сводка базового get-config, Bearer.
- `GET /v1/runtime` — фактический gRPC/report, Bearer; без client credentials.

Назначения приходят только от Backend; прямые Add/Remove через HTTP агента не публикуются. Межсерверный plain HTTP запрещён. Удалённая Panel использует verified HTTPS pull, описанный выше.

## Сборка и проверка

```sh
make test compose-check
XRAY_TEST_BINARY=/path/to/xray go test -race ./...
make image
```

Native integration использует установленный бинарник в изолированном контуре с временными сертификатами и явным разрешением loopback только в тестовом freedom. Интернет и рабочий профиль не требуются. Проверяются TCP TLS, XHTTP TLS, RPC round-trip и восстановление после настоящего рестарта ядра/агента.

`make image` собирает Linux amd64 бинарник локально и упаковывает scratch-образ без Docker Hub. После `docker save/load` запускайте `docker compose up -d --no-build --wait`. Основной Dockerfile собирает через Go image.

В `internal/xraypb/wire.proto` — документированный protobuf subset проверенной версии Xray; типы сгенерированы protoc-gen-go. Регенерация: `protoc --go_out=. --go_opt=paths=source_relative internal/xraypb/wire.proto`. Номера полей и upstream Typed.type/RPC paths менять только с native integration.

Контракты, C4 и sync map: `rules/`. Объём/ограничения: `docs/mvp-plan.md`. Предыдущие независимые CLI-прототипы сохранены в `scripts/` и исторических отчётах.

XHTTP extra: padding/obfs, session ID, sequence/uplink placement, размеры и интервалы POST, xmux передаются через native gRPC. Пользовательский JSON-шаблон Host (xrayJsonTemplateUuid) остаётся неподдерживаемым. Отдельный downloadSettings требует собственного stream-контракта и отклоняется явно. Обновление выполнять в порядке Agent → Backend. Подробности: rules/api/xhttp.md.

Подготовка probing через существующий Xray: [служебный SOCKS и PROBE-балансировщик](docs/probe-profile.md), [JSON-фрагмент](docs/examples/probe-profile-fragment.json). Это подготовленный профиль; кнопки probing ещё не входят в текущий релиз.

Автоматическая маршрутизация и проверки Host: [контракт и эксплуатация](rules/api/probing.md).

Управление группами, стратегиями и fallback: [контракт балансировщиков](rules/api/balancers.md).
