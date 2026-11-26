# Backyard Routing — Routing Agent

Go-агент для Remnawave Node **2.8.0** / Xray **26.6.27**: native gRPC, desired state и восстановление динамических VLESS outbound.

Backend: https://github.com/Rowolfs/routing-panel

## Подключение через SECRET_KEY

На каждой RunNode с Remnawave Node 2.8.0 / Xray 26.6.27 и host network:

1. В Backyard Panel → Ноды → Подключить Agent укажите адрес RunNode и порт 18083. Создайте и скопируйте SECRET_KEY.
2. Клонируйте репозиторий, подготовьте локальные credentials/runtime и .env:

```sh
cp .env.example .env
sh scripts/export-remnawave-credentials.sh .secrets remnawave-node
sh scripts/export-probe-runtime.sh remnawave-node .runtime
# В .env задать LOCAL_UID/LOCAL_GID (id -u / id -g), вставить SECRET_KEY из Panel.
docker compose up -d --build --wait
```

Из параметров подключения нужен только SECRET_KEY. NODE_ID и PANEL_URL в этом режиме не используются. Строка включает node UUID и server TLS identity; Agent не получает приватный клиентский ключ Panel. Порт mTLS API включён в SECRET_KEY (по умолчанию 18083), NODE_PORT нужен только для явного переопределения; разрешите доступ с сервера Backyard Panel. Панель сама передаёт desired state и читает отчёты каждые 5s. Служебные SOCKS/PROBE создаются автоматически. Локальная проверка процесса: curl -fsS http://127.0.0.1:18081/healthz; состояние Xray — в Panel.

Для перевыпуска замените SECRET_KEY и пересоздайте Agent. Journal/.state и dynamic assignments сохраняются. Не используйте journal другой ноды. После пересоздания контейнера Remnawave Node повторите export-remnawave-credentials, после обновления — также export-probe-runtime. SECRET_KEY не является секретом Remnawave Node: ключи двух систем не переиспользуются.

Автоматический установщик получает ключ из POST /api/provision/nodes/{UUID}/secret-key на Backyard Panel с отдельным installer Bearer; повторный запрос возвращает действующий ключ без ротации. Installer token остаётся у установщика — на RunNode сохраняется только SECRET_KEY. Полный [контракт](rules/api/agent-secret-key.md).

Старый HTTPS pull/JSON enroll остаётся режимом совместимости для существующих установок: [remote-agents](rules/api/remote-agents.md). Для нового подключения скачивать настройки и запускать enroll.sh не нужно.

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
