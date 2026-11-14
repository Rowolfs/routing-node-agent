# План MVP и подтверждённые ограничения

Текущий этап: первоначальный Compose-стенд с диагностикой. Полный MVP ещё не реализован.

## Подтверждено на стенде

- Remnawave Node: 2.8.0; Xray-core: 26.6.27; Linux amd64.
- Remnawave Node работает с network_mode: host; внутренний HTTP и Xray gRPC используют abstract Unix sockets.
- Runtime environment хранится в /run/s6/container_environment; обычный docker exec не наследует значения s6.
- /internal/get-config возвращает базовую конфигурацию; обнаружены DIRECT_FIRST (leastLoad) и FOREIGN_BALANCER (leastPing).
- В базовой конфигурации объявлены HandlerService, StatsService, RoutingService. Доступность конкретных RPC требует отдельной проверки.
- Текущий агент не меняет outbounds, inbounds или routing.rules.

## Следующие этапы

1. Перенести проверенные операции gRPC из диагностического прототипа в Go-адаптер агента: inventory, Add/Remove, обработка ошибок и таймаутов. Отчёт прототипа — grpc-probe.md. Отдельно остаются рабочий здоровый Foreign Host и сценарий leastLoad.
2. Проверить версию и реальные ответы Remnawave Panel API; собрать параметры VLESS/TLS/Reality и транспорта из Host и Profile; определить поддержанные сочетания.
3. Ввести PostgreSQL, Bridge UUID, назначения и ревизии desired state. Уникальность назначения: RunNode + balancer tag + Foreign Host UUID.
4. Реализовать локальный reconciliation, учёт принадлежащих Backyard outbound, обновления, удаление с подтверждением и восстановление после рестарта Xray/агента. Сохранять последнюю принятую ревизию локально.
5. Реализовать выбор RunNode/Host/балансировщика в панели, статусы операций и диагностику.
6. Реализовать mTLS для межсерверных соединений, безопасное управление ключами и ограничение доступа.
7. Добавить Ansible playbooks для RunNodes и Foreign Nodes. Сервисы Backyard всегда запускать через Docker Compose; Ansible управляет установкой и обновлением, а не назначениями.

## Правила проверки

- Readiness конфигурации, процесс агента и доступность Xray — разные состояния.
- Selectors сопоставляются с префиксами тегов; перед назначением проверять попадание тега во все группы, не ограничиваться выбранной.
- Для существующих leastPing/leastLoad отдельно подтвердить observatory; подтверждения из main Xray недостаточно.
- Не копировать статический FOREIGN outbound в Git: он содержит данные подключения.
- Не менять рабочий статический профиль ради проверки. Сначала подготовить обратимый изолированный тест и сохранить исходное состояние.

## Источники

- https://github.com/remnawave/node/blob/2.8.0/src/main.ts
- https://github.com/remnawave/node/blob/2.8.0/src/modules/internal/internal.controller.ts
- https://github.com/remnawave/node/blob/2.8.0/src/common/middlewares/token-auth.middleware.ts

## Пробелы документации

HTTP-контракт поддерживается вручную: в проекте нет OpenAPI-генератора. Команда генерации Postman: make postman.
БД и ERD отсутствуют, поскольку хранение назначений ещё не реализовано. Автоматическая проверка sync.yml пока не добавлена.
