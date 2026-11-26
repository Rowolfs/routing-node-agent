# Проверка SECRET_KEY/mTLS и API установщика

Сценарий пользователя: Panel сама подключается к Agent, на RunNode задаётся только SECRET_KEY. JSON download заменён копированием ключа, повторное чтение не вызывает перевыпуска.

Изолированный ручной контур использует настоящие Issue/Parse сертификатов, DirectAgents/NewFleet/Store и Agent Push handler, две разные node identities, PostgreSQL 15 и race instrumentation. Проверены: создание/get/idempotent provision API, отдельная installer auth без Admin прав, CSRF в admin endpoint, обязательный TLS 1.3/mTLS, отказ без client certificate и с server-only сертификатом в роли клиента, автоматические seed/desired/report и новая ревизия после назначения Host, диагностика двух нод и сохранность соседней при ротации. SECRET_KEY не появляется в inventory; в bundle нет приватного client key Panel или адреса Panel. В качестве получателя desired используется fixture engine; реальные revision/restart/ownership отдельно покрыты существующими native Xray integration tests. Рабочий Xray и рабочая БД не использовались.

Chromium: адрес/порт, копирование одной строки, отсутствие download, повторное чтение текущего ключа без записи, подтверждение ротации (cancel/accept), очистка поля при закрытии, независимые черновики нод и mobile widths 320/390/768/1024/1440; page errors отсутствуют. Постоянные тесты/проверки/fixtures не изменялись. Требуемые race/vet обоих Go модулей выполнены с отдельной TEST_DATABASE_URL и совместимым XRAY_TEST_BINARY.

Источники принципа Remnawave 2.8.0 проверены напрямую: src/main.ts (requestCert/rejectUnauthorized/TLS1.3), src/common/utils/decode-node-payload/decode-node-payload.ts (SECRET_KEY/base64 certificate bundle). Собственные сертификаты Backyard генерируются независимо; ключи Remnawave не запрашиваются/не импортируются.

Дополнительно проверены конкурентные installer запросы (один действующий ключ), сохранение endpoint при пропущенных параметрах и запуск реального cmd/agent только с SECRET_KEY при отсутствующем token file и игнорируемых NODE_ID/PANEL_URL. Для startup использованы несуществующие fixture Unix sockets, без подключения к рабочему Xray; health/TLS listeners и SIGTERM завершились штатно.

Порт Agent также включён в SECRET_KEY: отдельный NODE_PORT не требуется. Реальный cmd/agent проверен с нестандартным портом из bundle, TLS client identity, GET runtime, durable POST desired, отказом чужого NodeID/старой ревизии/неверного Bearer. Agent не контактировал с рабочим Xray; локальные сокеты были fixture-only.
