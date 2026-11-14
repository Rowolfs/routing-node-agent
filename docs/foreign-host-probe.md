# Проверка Bridge User на Foreign Hosts — 2026-11-14

## Результат

Успешное VLESS-подключение с предоставленным UUID **не подтверждено**. Рабочий FOREIGN на RunNode не изменялся. Проверка выполнялась в отдельном временном Xray 26.6.27 внутри Remnawave Node 2.8.0.

| Foreign Host | Проверка TCP/443 с RunNode | Reality | TCP TLS |
|---|---|---|---|
| FR_NODE1 | Таймаут за 5 секунд | Observatory: timeout | Не проверялся |
| BG_NODE1 | TCP устанавливается | Observatory: EOF | Observatory: EOF |
| ES_NODE1 | TCP устанавливается | Observatory: EOF | Observatory: EOF |

Ни один кандидат не стал healthy, поэтому проверка HTTP 204 через SOCKS → leastPing → Foreign Host не выполнялась. Её результат — «не подтверждено», а не успешное прохождение трафика.

Французский endpoint недоступен на TCP/443 со стенда в момент измерения: эта ошибка возникает до проверки VLESS UUID. EOF на других Hosts сам по себе не доказывает неверный UUID; возможны отказ авторизации, несовпадение клиентских/серверных параметров или проблема на публичном входе.

## Источник параметров и границы доступа

- Выполнялись только разрешённые GET /api/hosts и GET /api/nodes. Запросов к Users, Config Profiles и операций записи Remnawave не было.
- Для прототипа выбраны включённые Reality Hosts FR/BG/ES и TCP TLS Hosts BG/ES по существующим FO-тегам. Параметры inbound получены из activeInbounds.rawInbound; публичные адрес и порт — из Host.
- Reality public key вычислен локально через X25519 из private key профиля. Во временный Xray передавались только клиентские параметры с public key; private key не передавался и не сохранялся.
- У Reality-профиля flow отсутствует. Проверены вариант без принудительного flow и вариант xtls-rprx-vision из старого статического outbound; оба не дали успешной пробы. Для TCP TLS использован flow профиля.
- Переданный UUID использовался только в памяти и stdin как users[0].id. API token, UUID и готовые клиентские outbound в Git и файлы конфигурации не записывались.

## Почему нужен именно VLESS UUID

UUID записи пользователя Remnawave и VLESS UUID — разные поля. Для outbound.users[].id нужен VLESS UUID из пользовательского VLESS-подключения. Также пользователь должен быть разрешён на соответствующем иностранном inbound через настройки доступа Remnawave. Эти условия невозможно проверить разрешёнными запросами Hosts/Nodes: шаблоны inbound содержат пустые clients, а runtime-пользователей добавляет Remnawave.

Нужно уточнить источник предоставленного UUID и, при необходимости, получить VLESS UUID. Принадлежность пользователя Internal Squad и доступ к Foreign inbound остаются непроверенными; ограничения read-only Hosts/Nodes сохранены.

## Метод проверки

`scripts/foreign-host-probe.js` принимает клиентские outbound через stdin. Создаёт отдельный Xray с собственным abstract API socket и loopback SOCKS inbound/leastPing для каждого кандидата. Default outbound — blackhole. Учётных данных в стартовом файле нет; реальные VLESS outbound добавляются через gRPC stdin.

Во временном ядре дополнительно включён ObservatoryService. Статусы прочитаны через стандартный gRPC unary вызов GetOutboundStatus по локальному HTTP/2 сокету с минимальным декодером официального protobuf. В рабочем ядре API services не менялись. Ошибки очищаются от значений клиентских настроек перед выводом.

После теста RemoveOutbound подтвердил восстановление inventory временного ядра. Временный процесс завершён и его конфигурация удалена. Проверки подтвердили неизменность базового конфига, runtime inventory и идентичности процесса рабочего Xray.

Первоначальная ошибка тестового скрипта была в обработке нескольких JSON-ответов CLI на пакетный AddOutbound. Исправлена: результат команды проверяется по exit status, добавление — отдельным runtime inventory. Это не было отказом авторизации Bridge User.

## Записи измерений

- foreign-host-probe-reality-result.jsonl — Reality, flow из профиля, включая ObservationResult errors.
- foreign-host-probe-vision-result.jsonl — дополнительная Reality-проверка с принудительным Vision.
- foreign-host-probe-tls-result.jsonl — TCP TLS, включая ObservationResult errors.
- foreign-host-probe-tcp-result.json — отдельная проверка TCP/443 со стенда.

Syntax check скрипта: node --check scripts/foreign-host-probe.js. Функциональные проверки выполнены реальным установленным бинарником и gRPC, не mock.

## Следующая проверка

После уточнения VLESS UUID и доступа к Foreign inbound повторить изолированный тест. Успехом считать одновременно healthy observatory и HTTP 204 через SOCKS; затем можно проверять реальное назначение на рабочей RunNode отдельным шагом.

## Первичный контракт

https://github.com/XTLS/Xray-core/blob/v26.6.27/app/observatory/command/command.proto

https://github.com/XTLS/Xray-core/blob/v26.6.27/app/observatory/config.proto

Поле учётных данных VLESS в публичном контракте Remnawave: [vlessUuid](https://github.com/remnawave/backend/blob/main/libs/contract/models/users.schema.ts).
