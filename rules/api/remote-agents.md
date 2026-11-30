# Совместимость: прежний HTTPS pull

Для новых подключений используйте [SECRET_KEY/mTLS](agent-secret-key.md). Этот документ описывает сохранённый legacy transport.

Центральная Panel/PostgreSQL размещается независимо от Remnawave Nodes. В режиме HTTPS pull агент сам устанавливает соединение с панелью и проверяет её TLS-сертификат. Каждая нода аутентифицируется отдельным Bearer token. Для новых установок используется mTLS.

Администратор синхронизирует inventory, выбирает «Подключить Agent» в Nodes, вводит публичный HTTPS origin Panel и скачивает JSON (version=1,node_id,panel_url,agent_token). POST /api/nodes/{id}/agent создаёт credential, PUT перевыпускает его с немедленным отзывом старого. Требуются Basic Admin и CSRF. Повторный POST возвращает 409. Токен возвращается только этим ответом; БД хранит SHA-256 случайных 256 bits в node_agents. Inventory показывает remote_agent и не возвращает digest/token. Перевыпуск не меняет desired routing, revision, назначения и ownership; last_seen/report очищаются до следующего отчёта. Отозванные credentials отклоняются на desired/report/bootstrap/commands/result.

Store разделяет desired state, ревизии, импорт routing и отчёты по node UUID. Agent token одной ноды не открывает endpoints другой, включая служебные команды. GET /api/balancers?node_id=UUID и POST /api/rules?node_id=UUID выбирают соответствующую RunNode; каталог Rules общий, native validation выполняется на выбранной ноде. Raw/effective/inbounds/TestRoute и probes используют тот же node-scoped dispatcher. GET /api/balancers без node_id возвращает пустую сводку.

## Временные команды диагностики

GET /agent/v1/nodes/{id}/commands: Bearer, long polling до 20s; 204 при отсутствии команды, 200 {id,method,path,body?,deadline}. body — base64 JSON bytes. POST /agent/v1/nodes/{id}/result: {id,status,body}, body — base64 JSON bytes. Результат принимает только node-владелец доставленной и неистёкшей команды; иначе 409. Токен не передаётся внутри команды. Все команды существуют только в памяти, без payload/log persistence; после рестарта Panel вызывающий запрос получает ошибку и может быть повторён пользователем. Desired state и ownership доставляются отдельно и сохраняют прежнюю надёжность.

Allowlist: GET discovery/config raw/config effective/inbounds/route-test, POST route-test/rules validate/probes. Нет shell, произвольного URL или прямых Add/Remove. Агент вызывает локальный http.Handler, добавляя собственный Bearer в памяти; Docker socket не монтируется. Максимум 4 команды на ноду / 64 суммарно; запрос до 2 MiB, ответ до 32 MiB, JSON результата до 45 MiB, deadline не более 55s. Агент проверяет allowlist, размеры и deadline независимо и исполняет до 4 команд одновременно. Reconcile и desired/report polling работают независимо от диагностики. При разрыве повторного исполнения доставленной команды нет; таймаут не доказывает отсутствие побочного эффекта. Probes используют прежние cleanup/ownership, маршрутизация применяется только через durable desired state.

## Развёртывание

Panel слушает loopback. Для HTTPS pull опубликуйте её за HTTPS reverse proxy с сохранением Host и таймаутом для long polling (например 90s). На RunNode достаточно исходящего TCP/443 к Panel. `sh scripts/enroll.sh /path/to/backyard-agent.json` записывает UUID, адрес панели и токен в `AGENT_ENROLLMENT` в `.env`. Оставьте `SECRET_KEY` пустым. Для частного CA задайте PEM в `CONTROL_CA_PEM`. Экспорт Remnawave credentials записывает `REMNAWAVE_CREDENTIALS` в тот же `.env`. Запуск и обновление выполняются через `docker compose up -d --build --wait`.
