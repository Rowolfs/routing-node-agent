# Проверка нескольких RunNodes — 26.11.2026

Реализованы node-scoped enrollment/rotation, HTTPS pull commands и выбор нескольких серверов. Новый transport ADR 0004 заменяет прежнюю bootstrap-only схему; локальная совместимость сохранена.

Проверено:

- go test -race ./... и go vet ./... обоих модулей. Panel — с отдельной PostgreSQL 15; Agent — с совместимым XRAY_TEST_BINARY, native tests запущены без cache через -count=1.
- Изолированный ручной контур: настоящие NewFleet/Store и NewRemote/RunCommands с -race, временный HTTPS сертификат и отдельная тестовая БД. Два Agent worker с диагностическими fixture handlers: enrollment, CSRF, validation relay, raw/effective/inbounds/TestRoute, probes, отдельные routing seeds и desired assignments. Один Host назначен двум нодам; desired каждой содержит только своё назначение. Cross-node Bearer отклоняется на всех Agent endpoints; перевыпуск отзывает прежний credential, соседний агент продолжает работать. Недоверенный TLS, внешний HTTP и истёкшие result отклоняются. Token не возвращается в inventory.
- Browser Chromium: два управляемых сервера и один неподключённый, выбор сервера, изолированные drafts/reload, Save confirmation, enrollment/download и очистка токена при закрытии. Навигация без мутаций; размер 320/390/768/1024/1440 без горизонтального overflow, page errors отсутствуют.
- scripts/enroll.sh: установка и повторная установка в temp directory, сохранение прочих env, права token 0600, отказ смены node UUID при существующем ownership; central init-secrets без локального Agent и сохранение master-key.
- Docker images и docker compose config --quiet обоих модулей.

Ручной multi-node контур проверяет транспорт и разделение данных на fixture handlers; он не является проверкой двух реальных удалённых Remnawave Nodes. Реальное gRPC/restart/ownership проверено отдельно существующими native integration tests в изоляции. Рабочие БД, Xray и журналы для тестов не использовались. Постоянные тесты и их фикстуры не изменялись; временные smoke harness удалены из репозиториев.
