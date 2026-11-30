# Backyard Routing — Routing Agent

Go-агент для Remnawave Node **2.8.0** / Xray **26.6.27**: native gRPC, desired state и восстановление динамических VLESS outbound.

Backend: https://github.com/Rowolfs/routing-panel

## Подключение через SECRET_KEY

На каждой RunNode с Remnawave Node 2.8.0 / Xray 26.6.27 и host network:

1. В Backyard Panel → Ноды → Подключить Agent укажите адрес RunNode и порт 18083. Создайте и скопируйте SECRET_KEY.
2. Клонируйте репозиторий, подготовьте локальные credentials/runtime и .env:

```sh
sh scripts/export-remnawave-credentials.sh remnawave-node
sh scripts/export-probe-runtime.sh remnawave-node .runtime
sudo install -d -m 700 -o 1000 -g 1000 .state
# Вставьте SECRET_KEY в .env.
docker compose up -d --build --wait
```

Первый скрипт создаёт `.env` с правами `0600` и обновляет `REMNAWAVE_CREDENTIALS`. Для записи журнала контейнер использует UID/GID `1000:1000`. Если каталог из `STATE_DIR` уже существует, сохраните его содержимое и при необходимости смените владельца каталога и существующих файлов на `1000:1000`.

`SECRET_KEY` включает UUID ноды, TLS-данные и порт агента (по умолчанию `18083`). `NODE_PORT` позволяет явно переопределить порт. Разрешите входящие подключения к этому порту с сервера Panel. Локальная проверка процесса — `curl -fsS http://127.0.0.1:18081/healthz`. Статус соединения с Xray доступен в Panel.

После пересоздания Remnawave Node повторите экспорт credentials и выполните `docker compose up -d --wait`, чтобы агент получил новое окружение. После обновления образа Remnawave Node повторите также экспорт runtime. Для перевыпуска ключа замените `SECRET_KEY` и выполните `docker compose up -d --wait`.

Автоматический установщик получает ключ из `POST /api/provision/nodes/{UUID}/secret-key` с отдельным installer Bearer. Повторный запрос возвращает действующий ключ. [Контракт API](rules/api/agent-secret-key.md).

Для действующих подключений через [HTTPS pull](rules/api/remote-agents.md) `sh scripts/enroll.sh /path/to/backyard-agent.json` записывает данные в `AGENT_ENROLLMENT` в `.env`. При переходе со старого локального bootstrap подключите эту же ноду через `SECRET_KEY` и сохраните каталог состояния.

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

Назначения приходят только от Backend; прямые Add/Remove через HTTP агента не публикуются. Подключение между серверами использует mTLS или проверенный HTTPS pull.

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
