# Реализованный объём MVP

## Реализовано

- Постоянный Go gRPC-адаптер Xray 26.6.27: Stats, ListOutbounds, AddOutbound, RemoveOutbound, GetBalancerInfo; ObservatoryService читается при наличии.
- Балансировщики/selectors читаются из внутреннего get-config Remnawave Node 2.8.0. Runtime inventory читается отдельно через gRPC.
- PostgreSQL: inventory, Bridge VLESS UUID, назначения, ревизии, tombstones, отчёты и события. Секретные значения AES-GCM, master-key вне БД.
- Read-only синхронизация Remnawave Panel: только GET /api/hosts и GET /api/nodes, rawInbound используется временно; server private keys не сохраняются.
- Нормализация VLESS TCP TLS/Reality и базового XHTTP TLS/Reality. Host public address/port и security override учитываются отдельно от внутреннего inbound.
- Агент получает полный desired state каждые 5s, хранит локальный журнал 0600, восстанавливает управляемые outbound после потери runtime-состояния. Backend не требуется для исполнения последней принятой ревизии.
- Ownership receipt записывается до Add. При Remove проверяются журнал, runtime hash и отсутствие тега в статическом профиле. Неизвестные теги не удаляются, даже если похожи на Backyard.
- Backend подтверждает tombstone только по актуальному полному отчёту, когда тег отсутствует и в ownership, и в фактическом runtime inventory. Потеря локального журнала не позволяет ложно подтвердить удаление.
- Для leastPing/leastLoad тег проверяется одновременно по selectors балансировщика и observatory; изменение профиля снимает небезопасный owned outbound.
- Минимальная панель: настройка Bridge, выбор RunNode/Host/балансировщика, добавление/удаление, ошибки, health и события. Визуальная переработка отложена.
- Оба приложения и PostgreSQL разворачиваются Docker Compose.

## Проверки

- Native Xray integration: VLESS TCP TLS и XHTTP TLS действительно передают HTTP 204, leastPing выбирает динамический outbound, Remove исключает его.
- Native восстановление: отдельный реальный Xray перезапущен, новый экземпляр агента восстановил outbound из журнала без Backend, статический DIRECT сохранён.
- SQL/HTTP integration: шифрование, неверный master-key, duplicate assignment, ревизии, disable/re-enable Host, смена Bridge, CSRF, разделение admin/agent полномочий, подтверждение удаления и защита потерянного журнала.
- Исторические внешние тесты реальных Foreign Hosts: docs/foreign-host-probe.md. Они не подтверждали успешность предоставленного Bridge UUID. Для актуальной доступности нужен отдельный повторный сетевой тест.

## Остаётся за рамками этих четырёх этапов

- mTLS и удалённые agent endpoints: текущие Backend/Agent URL ограничены loopback. Зарегистрирован один агент NODE_ID; остальные RunNodes отображаются без возможности назначения до подключения агента.
- Ansible playbooks для RunNodes и Foreign Nodes.
- Полный дизайн интерфейса, роли пользователей, Probe Engine, site/censorship checks, автоматический failover, routing.rules editor.
- Mux/sockopt/masks/custom JSON templates и расширенные XHTTP параметры: показываются неподдержанными, не игнорируются молча.
- После пересоздания Remnawave Node контейнера нужно обновить runtime credentials экспортирующим скриптом; обычный рестарт только Xray использует прежние сокеты.

Applied означает подтверждённую конфигурацию. Unknown health не означает недоступность; выбранный leastPing тег и положительный ObservatoryService — отдельные наблюдения.
