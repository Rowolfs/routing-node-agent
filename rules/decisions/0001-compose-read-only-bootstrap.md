# 0001. Диагностический стенд в Docker Compose

- Контекст: требуется использовать существующую статическую RU-ноду Remnawave Node 2.8.0 как стенд. Исходников приложения до инициализации не было.
- Решение: отдельные приватные репозитории и Compose-проекты, Go-сервисы без внешних зависимостей; начальный этап только читает конфигурацию. HTTP слушает loopback. Веб-доступ через SSH tunnel.
- Основание: в исходниках Node 2.8.0 существуют /internal/get-config, token middleware и abstract Unix socket. На стенде проверены чтение конфигурации, host networking, версии Node 2.8.0 и Xray 26.6.27.
- Последствия: host network нужен для abstract sockets существующей host-network ноды. На другой схеме размещения потребуется общий network namespace. У агента нет Docker socket и привилегий. После пересоздания Remnawave Node нужно повторно экспортировать runtime credentials.
- Ограничения: mTLS, gRPC Add/Remove, reconciliation, PostgreSQL, Remnawave Panel API и Ansible ещё не реализованы. Текущий внутрисерверный HTTP не предназначен для удалённых агентов. Полная конфигурация Node не является инвентарём динамических outbound и не доказывает здоровье ядра.
