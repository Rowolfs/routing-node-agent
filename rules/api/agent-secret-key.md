# SECRET_KEY и API установщика

Основной сценарий повторяет принцип Remnawave Node 2.8.0: одна строка SECRET_KEY содержит trust bundle, Agent поднимает mTLS API, Panel сама подключается и передаёт desired state. Реализация Backyard независима от формата и ключей Remnawave; их сертификаты/SECRET_KEY не импортируются. Из Remnawave читаются UUID и адрес ноды прежним read-only inventory.

## Установка

В Panel → Ноды → Подключить Agent задаются адрес RunNode и порт (по умолчанию 18083). Панель генерирует и копирует SECRET_KEY. На RunNode в .env достаточно SECRET_KEY=<строка>; NODE_ID и PANEL_URL определяются автоматически/не используются в этом режиме. После подготовки local Remnawave runtime прежними export-скриптами запустить docker compose up -d --build --wait. Agent берёт порт из SECRET_KEY (по умолчанию в Panel 18083), NODE_PORT — необязательный override; локальный healthcheck остаётся 127.0.0.1:18081. Доступ к NODE_PORT следует разрешить серверу Backyard Panel. Публичный HTTPS hostname самой Panel для связи с Agent не требуется; TLS устанавливается напрямую по адресу RunNode.

Bundle — standard base64 JSON {version:1,node_id,port,token,ca_cert,node_cert,node_key}. Token — случайные 256 bits; каждый RunNode имеет отдельный CA. Agent получает только свою server identity, Panel client certificate/key остаются в Backend. TLS 1.3, обязательный клиентский сертификат и проверка EKU/CA; Panel проверяет server SAN backyard-node через CA этой ноды. Проверка сертификата не отключается; DNS SAN постоянный, identity изолируется отдельным CA. CA private key не сохраняется. Server/client сертификаты действуют два года, CA три года; при истечении перевыпустить SECRET_KEY и пересоздать Agent.

Panel каждые 5s независимо для каждой ноды читает первый routing seed, импортирует его один раз, отправляет полный durable desired state POST /v1/desired и получает фактически наблюдённый GET /v1/runtime report. Agent принимает ревизии прежним Engine.Accept, применяет изменения существующим reconciliation и сохраняет ownership. Сбой Panel не стирает последний desired state. POST не означает applied: подтверждение только по наблюдённому report. Диагностика Raw/effective/TestRoute/inbounds/probes идёт напрямую по тому же mTLS. Last error соединения показывается в списке нод; ключи/адреса сетевых ошибок не логируются.

## API администратора

POST /api/nodes/{id}/agent {address,port} создаёт подключение; PUT перевыпускает с отзывом старой пары сертификатов и token. Требуются Admin Basic + X-Backyard-Request:1/Origin checks. GET того же endpoint возвращает текущий SECRET_KEY/адрес/порт администратору. UI показывает копирование SECRET_KEY, без скачивания JSON. Перевыпуск требует подтверждения, не меняет routing/assignments/ownership.

Ответ: {node_id,transport:"mtls",secret_key,address,port}. Значения credential хранятся зашифрованными AES-GCM в node_agents.connection с AAD agent:<node UUID>; в inventory/settings/report не возвращаются. GET позволяет восстановить ключ без его замены. Token hash по-прежнему используется для node-bound Bearer. Обязателен master-key в backup.

## API автоматического установщика

Отдельный PROVISION_TOKEN_FILE=/run/secrets/provision-token. scripts/init-secrets.sh создаёт токен (0600), существующие ключи сохраняет. Без файла API выключен (401). Этот Bearer имеет права provisioning всех зарегистрированных в inventory нод; не открывает Admin API, Bridge UUID, desired state и другие runtime endpoints. Не использовать токен Remnawave или node SECRET_KEY в его роли. Endpoint доступен по HTTPS reverse proxy Panel или локальному SSH tunnel; Bearer нельзя передавать по внешнему plain HTTP.

- POST /api/provision/nodes/{UUID}/secret-key — create-or-get, JSON {address?,port?,rotate?:false}. Address по умолчанию из Remnawave inventory, port=18083 для нового подключения. Для существующего подключения пропущенные параметры сохраняются. Повторный запрос возвращает тот же ключ и не сбрасывает last_seen/revision. Явный другой адрес/порт без rotate возвращает 409 agent_endpoint_conflict. Конкурентные одинаковые запросы сходятся к одному credential.
- GET /api/provision/nodes/{UUID}/secret-key — получить действующий ключ, 404 если ещё не создан.
- POST с rotate:true — намеренная замена; при отсутствии address/port сохраняет существующий endpoint. Старый Agent требует установить новый SECRET_KEY и пересоздать контейнер.

Все успешные ответы 200, Cache-Control:no-store. Bearer обязателен, Basic Auth на installer endpoint не принимается. Установщик может брать UUID/адрес из Remnawave Nodes API, затем вызывать Backyard API и устанавливать только SECRET_KEY на соответствующей RunNode. Ключ установщика остаётся у установщика, не сохраняется в .env агента.

```sh
curl --fail-with-body -sS -X POST \
  'https://backyard.example.com/api/provision/nodes/NODE_UUID/secret-key' \
  -H 'Authorization: Bearer INSTALLER_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"port":18083}'
```

Прежние local bootstrap и remote HTTPS pull остаются совместимыми. Старый JSON/enroll.sh применяется только к прежнему pull-режиму и не нужен для нового подключения через SECRET_KEY. Этот контракт заменяет основной onboarding ADR 0004, см. ADR 0005.

Источники принципа Remnawave 2.8.0: https://github.com/remnawave/node/blob/2.8.0/src/main.ts и src/common/utils/decode-node-payload/decode-node-payload.ts. Код не копируется; используется собственный, изолированный протокол Backyard.
