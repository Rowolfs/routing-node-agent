# Проверка начального стенда — 2026-11-14

## Окружение

Linux amd64, Remnawave Node 2.8.0, Xray 26.6.27. Существующая нода использует host network.
Компоненты Backyard запущены раздельными Compose-проектами в `$HOME/backyard-routing/routing-node-agent` и `$HOME/backyard-routing/routing-panel`.

## Выполнено

- `go test -race ./...` и `go vet ./...` в обоих репозиториях: успешно.
- `docker compose config --quiet` локально и на сервере: успешно.
- OpenAPI и автоматически полученные через openapi-to-postmanv2 коллекции Postman разобраны как JSON.
- `make image`: локальная компиляция Go, сборка scratch-образов, docker save/load на сервер.
- `docker compose up -d --no-build --wait`: оба контейнера healthy.
- GET /healthz у обоих сервисов: 200.
- Неавторизованные запросы к агенту, странице панели и API панели: 401.
- Авторизованный GET /v1/discovery: 200; авторизованный GET /api/discovery: 200.
- Сводки агента и панели совпадают: DIRECT_FIRST (leastLoad), FOREIGN_BALANCER (leastPing).
- Проверены ответы API: токен агента, пароль администратора, поля clients и privateKey отсутствуют.
- GET / с Basic Auth возвращает HTML страницы. Визуальная браузерная проверка ещё не выполнялась.
- Порты 18080 и 18081 слушают только 127.0.0.1.
- После запуска Backyard время старта контейнера Remnawave Node и PID существующего Xray остались прежними.

## Ограничения

- Сборка основного Dockerfile не завершилась: Docker Hub вернул 502 при загрузке golang:1.24.4-alpine. Проверен альтернативный путь make image / Dockerfile.prebuilt.
- Mermaid-диаграммы записаны по шаблону C4; проверка отдельным renderer ещё не выполнялась.
- Добавление/удаление outbound, gRPC inventory, observatory, desired state и рестарты Xray этим этапом не проверялись.
- Статическая конфигурация существующей ноды не изменялась; raw config в репозиторий не сохранялся.

## Доступ

Панель: `ssh -N -L 18080:127.0.0.1:18080 deploy@<test-host>`, затем http://127.0.0.1:18080.
Логин admin; пароль хранится в `$HOME/backyard-routing/routing-panel/.secrets/admin-password` на сервере.

Последующий этап проверки gRPC описан в [grpc-probe.md](grpc-probe.md). Исходный отчёт выше относится только к запуску диагностических сервисов.
