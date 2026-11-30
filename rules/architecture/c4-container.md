# C4 Container

Текущие реализованные компоненты и связи управления outbound. XHTTP extra нормализуются Backend и сериализуются Agent в protobuf Xray 26.6.27; пользовательские JSON-шаблоны Host не применяются.

```mermaid
C4Container
  System_Boundary(system, "Routing Agent / Docker Compose") {
    Container(agent, "agent", "Go / gRPC", "Reconciliation, диагностика, native validation, TestRoute, polling")
    ContainerDb(journal, "Локальный журнал", "JSON / fsync / 0600", "Принятая ревизия и ownership receipts")
  }
  System_Ext(panel, "Routing Panel", "Desired state и отчёты")
  System_Ext(node, "Remnawave Node 2.8.0", "Базовый get-config")
  System_Ext(xray, "Рабочий Xray", "Выполняет маршрутизацию")
  Rel(agent, journal, "Атомарно сохраняет перед изменениями", "Filesystem")
  Rel(panel, agent, "POST /v1/rules/validate без изменения runtime", "mTLS / TLS 1.3")
  Rel(panel, agent, "POST desired / GET runtime каждые 5s", "mTLS / TLS 1.3")
  Rel(agent, node, "Читает balancers и статические теги", "Abstract Unix HTTP")
  Rel(agent, xray, "Сверяет и применяет управляемые outbound", "gRPC / abstract Unix socket")
```

Подготовка будущего probing без второго рабочего Xray: [служебный профиль](c4-component-probe-profile.md). Фрагмент проверен локально и ещё не применён к рабочему профилю.

Контроллер routecontrol компилирует owned routing установленным Xray convert pb, сохраняет API route, создаёт PROBE_BLOCK/SOCKS через gRPC и проверяет ruleTag inventory. Служебный профиль вручную не требуется после включения контроллера. БД становится источником routing; Backend автоматически импортирует routing один раз; UI запускает TCP ping и Proxy GET, сохраняя публичный результат в PostgreSQL.

Администратор может явно запросить raw base JSON Node через Backend → Agent → локальный get-config. Этот путь возвращает конфиденциальный документ без хранения/кэширования; обычные отчёты остаются без credentials.

Рабочий вид конфигурации: Backend запрашивает у Agent диагностическую сборку base JSON Node + применённый routing + ownership outbound, сверенные с gRPC inventory. Pending и непредставленные компоненты показываются отдельно; snapshot не изменяет состояние.

Управление балансировщиками: Backend хранит определения групп, выделяет изолированные наблюдаемые namespaces и атомарно сохраняет ревизии routing. Agent применяет стратегию/fallback существующим контроллером; общий observatory обнаруживает членов всех групп. Панель отделяет цели маршрутизации от групп и разрешает назначения после подтверждения применённого определения.

Логический fallback между группами: UI показывает только выбор target, Backend хранит и проверяет ациклический граф. Agent автоматически создаёт loopback outbound и виртуальное dispatch-правило, сохраняет ownership receipts и очищает устаревшие переходы. Новых сетевых listeners нет.

Rules: Backend хранит зашифрованный независимый каталог и versioned snapshots назначений. Draft и DnD применяются только атомарным Save RunNode. Agent предоставляет read-only native validation; полный routing заменяется существующим контроллером, сохраняя API/PROBE сверху и DEFAULT последним. Редактор порядка не добавлен.

Отдельный тестер маршрутизации: Dashboard → Backend → Agent → native RoutingService.TestRoute текущего Xray. Конфигурация/черновики/журналы не изменяются. Результат — выбранный outbound, без достоверного имени правила/балансировщика; DNS и webhook совпавшего правила могут сработать по семантике Xray.

Тестер сопоставляет собственный fallback outbound с исходной и резервной группами по подтверждённому применённому плану агента и runtime ownership; панель показывает направление перехода, не предполагая конечный Host.

Самостоятельные outbound: UI → атомарный Save Backend (refs → assignment tags, проверка ссылок Rules) → desired Agent → ownership reconciliation → Xray Add/Remove. В БД и desired balancer="@outbound", в runtime нет такой группы; standalone tags не входят в selectors. См. [контракт](../api/outbounds.md).

Правило из inbound: Dashboard запрашивает metadata Backend → Agent; Agent пересекает base Node inbounds с runtime HandlerService и исключает служебные входы. В браузер идут только tag/protocol. Выбор сохраняет обычный RuleTemplate; применение остаётся прежним атомарным Save. См. [контракт](../api/inbound-rules.md).

Speed probe: UI → Backend → Agent → существующий PROBE SOCKS/Xray → выбранный VLESS Host → Cloudflare download/upload. Последовательные ограниченные потоки без сохранения payload на диск; результаты сохраняются как kind=speed. См. [контракт](../api/speed-probe.md).

Диагностика проб: Agent HTTP trace → безопасные stage/error/status → Backend allowlist → сохранённый ProbeResult → отдельные результаты ↓/↑ в Dashboard. Сырые сетевые ошибки и credentials не передаются; legacy результаты без stage совместимы.


Для прежних подключений доступен HTTPS pull с отдельным Bearer для каждой ноды. Агент сам подключается к панели. Диагностика идёт через ограниченный in-memory command relay. См. [ADR 0004](../decisions/0004-remote-agent-pull.md) и [контракт](../api/remote-agents.md).

Основной onboarding: [ADR 0005](../decisions/0005-agent-mtls-secret-key.md). Panel инициирует mTLS к каждой RunNode; SECRET_KEY задаёт node/server identity, клиентский private key остаётся в Backend. Provision API выдаёт действующий ключ установщику; encrypted credentials в PostgreSQL. Direct worker передаёт durable desired и получает наблюдённый report.

Docker Compose передаёт `SECRET_KEY` или `AGENT_ENROLLMENT` и локальные credentials из `.env`. UUID берётся из данных подключения. Контейнер записывает журнал в `STATE_DIR` от имени UID/GID 1000:1000.
