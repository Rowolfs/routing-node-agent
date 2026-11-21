# Проверка четырёх этапов — 2026-11-21

## Реализовано

- Нативный Go gRPC адаптер для Xray 26.6.27 и чтение базовой конфигурации Remnawave Node 2.8.0 через внутренний abstract Unix socket.
- Read-only inventory Remnawave, PostgreSQL, зашифрованный Bridge VLESS UUID, назначения и ревизии.
- Desired state, локальный durable journal, ownership/hash protection, автоматическое восстановление runtime и tombstone acknowledgement.
- Минимальные формы выбора RunNode/Host/балансировщика, добавление и удаление, ошибки, состояние применения, health и события.
- Проверка совпадения нового тега с selectors балансировщика и observatory для leastPing/leastLoad; небезопасные назначения отклоняются.

## Автоматические проверки

Оба репозитория: `go test -race ./...`, `go vet ./...`, `docker compose config --quiet`, `git diff --check`.

Agent suite запущен с `XRAY_TEST_BINARY`, указывающим на бинарник 26.6.27 со стенда. Проверены HTTP 204 через настоящий VLESS TCP TLS и XHTTP TLS, выбор динамического outbound leastPing, Add/Remove и восстановление после рестарта отдельного настоящего Xray из локального журнала без Backend. Статические и чужие outbound защищены.

Panel suite запущен с отдельным PostgreSQL 15 через `TEST_DATABASE_URL`. Проверены ciphertext, неправильный master-key, жизненный цикл SQL/HTTP, ревизии, stale reports, обновление Host/Bridge, дубликаты, disable/re-enable, CSRF и разделение полномочий admin/agent. Потеря журнала не позволяет подтвердить удаление оставшегося runtime outbound.

## Стенд

Первое развёртывание через Docker Compose прошло успешно. На работающем Xray подтверждены создание назначения, runtime Add, перезапуск только агента, временная остановка Backend, сохранность БД, runtime Remove и восстановление исходного inventory. Рабочий Remnawave/Xray не перезапускался. Измерения: `deployment-smoke-2026-11-21.json` в репозитории Panel.

Это подтверждает управление конфигурацией, но не работоспособность Foreign подключения: health этой пробы остался unknown. Исторические изолированные проверки Foreign Hosts не получили HTTP 204 с предоставленным UUID. Этап успешного реального Foreign-трафика остаётся неподтверждённым; UUID/доступ пользователя к иностранным inbound нельзя проверить разрешёнными GET Hosts/Nodes.

## Границы текущей реализации

Backend и один зарегистрированный агент работают на одном сервере через loopback. Удалённое HTTP подключение запрещено до mTLS. Ansible, полноценный дизайн интерфейса и расширенные transport настройки остаются следующими этапами. При пересоздании контейнера Remnawave Node требуется повторный экспорт runtime credentials.

## Доставка и ограничение стенда

Сборка на ограниченном тестовом сервере вызвала рост нагрузки и задержку SSH. Build-процесс остановлен; SSH восстановлен, контейнеры Panel, Agent и PostgreSQL healthy, Remnawave не перезапускался. Сборка перенесена на локальную машину; готовые бинарники переданы через rsync, оба Docker Compose приложения обновлены и healthy. На этом сервере дальнейшие Go-сборки выполнять локально.

## Реальные Foreign Hosts

Повторная изолированная проверка пяти нормализованных templates из новой БД завершилась 2026-11-21: FR/BG/ES Reality и BG/ES TCP TLS возвращают EOF, healthy/HTTP 204 не получены. Рабочие base config, runtime inventory и процесс Xray не изменились. Запись: `routing-panel/docs/foreign-host-probe-2026-11-21.jsonl`. EOF сам по себе не устанавливает причину отказа. Проверка VLESS UUID и разрешённого доступа пользователя к иностранным inbound остаётся отдельным открытым пунктом.

## Финальная проверка

После доставки последней версии повторены обнаружение observatory selectors, создание назначения, runtime Add, удаление, acknowledgement по полному inventory и восстановление исходного списка outbound. Все проверки успешны; health Foreign остаётся unknown. Результаты: `routing-panel/docs/deployment-final-smoke-2026-11-21.json`. PID рабочего rw-core совпадает с baseline до всех изменений. Тестовых назначений в активном состоянии не осталось.
