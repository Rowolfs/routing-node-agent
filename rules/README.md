# Routing Agent

Начальный диагностический сервис Backyard Routing; текущая реализация работает только на чтение.

- Стек: Go 1.24, net/http, Docker Compose; внешних Go-зависимостей нет.
- Запуск: `docker compose up -d --build`. Проверка: `make test compose-check`.
- Вход: `cmd/agent/main.go`; HTTP: `internal/server/server.go`.
- Перед изменением интеграции читать `architecture/c4-container.md` и `../docs/mvp-plan.md`.
- Тестовый gRPC-контур описан в `architecture/c4-component-grpc-probe.md`; результат — в `../docs/grpc-probe.md`.
- Проверка реальных Foreign Hosts: `architecture/c4-component-foreign-host-probe.md`; учётные данные допускаются только через stdin.
- Перед изменением HTTP читать `api/openapi.yaml`; обновить контракт и выполнить `make postman`.
- `sync.yml` сопоставляет документацию и исходники; автоматический drift-check пока не реализован.

## Правила проекта

- Целевая версия Remnawave Node — 2.8.0; версия Panel проверяется отдельно.
- Docker Compose обязателен для запуска сервиса.
- Секреты, raw Xray config и реальные адреса подключения не коммитить.
- `healthz` подтверждает только работу процесса, а не работоспособность Xray.
- HTTP-сервис остаётся в режиме чтения; обратимый gRPC-тест запускается отдельно через scripts/xray-grpc-probe.js --apply на согласованном стенде.
- Новые возможности показывать как работающие только после реализации и проверки.
- Источник конфигурации: abstract Unix socket Node; содержимое отдаётся только в виде разрешённой сводки.
- Не добавлять Docker socket в контейнер; экспорт секретов выполняется отдельным скриптом на хосте.
