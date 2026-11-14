# Проверка Xray gRPC — 2026-11-14

## Результат

Техническая возможность динамического AddOutbound/RemoveOutbound подтверждена на работающем Xray **26.6.27 (45cf289)** в контейнере Remnawave Node **2.8.0**. Рабочий observatory обнаруживает динамически добавленный тег. Положительный сценарий observatory → Alive → выбор leastPing подтверждён в отдельном процессе того же бинарника.

Рабочий статический FOREIGN не получил подтверждения работоспособности: GetBalancerInfo(FOREIGN_BALANCER) до эксперимента возвращал пустую цель. Этот факт нельзя считать доказательством конкретной причины отказа Foreign Node.

## Что и как проверялось

Клиент — установленный Xray CLI, который вызывает настоящие gRPC RPC, а не mock. Транспорт: `unix-abstract:<runtime socket>`. Runtime socket прочитан из окружения s6 внутри Node. Постоянный Go HTTP-сервис агента не менялся и остаётся read-only.

| Проверка | Рабочий Xray | Изолированный процесс того же Xray |
|---|---|---|
| StatsService/GetSysStats | Успешно | Успешно |
| HandlerService/ListOutbounds | Исходные BLOCK, DIRECT, DNS_OUT, FOREIGN | Исходный BASE_DIRECT |
| RoutingService/GetBalancerInfo | Отвечает; FOREIGN_BALANCER возвращал пустую цель | Изначально пустая цель |
| HandlerService/AddOutbound | Добавлен уникальный VLESS TCP Reality canary | Добавлен динамический freedom |
| Runtime inventory после Add | Новый тег присутствует | Новый тег присутствует |
| Обнаружение observatory | Подключения к локальному отвергающему приёмнику | HTTP-запрос к локальному серверу, ответ 204 |
| Успешный выбор leastPing | Не проверялся: canary специально неработоспособен | Выбран BYR_TEST_DYNAMIC после успешной пробы |
| HandlerService/RemoveOutbound | Успешно, исходный inventory восстановлен | Успешно, inventory восстановлен |
| После удаления | После завершения текущей пробы новых подключений нет | Тег перестал выбираться, новые HTTP-пробы прекратились |
| Перезапуск ядра при Add/Remove | Не выполнялся; идентичность процесса сохранена | Не выполнялся между Add/Remove; процесс завершён после теста |

## Безопасность рабочего эксперимента

- Использован клон исходного FOREIGN в памяти; изменены только тег и адрес/порт назначения на локальный приёмник.
- Приёмник сразу закрывал TCP-соединение: успешные Reality handshake и HTTP probe невозможны. Согласно реализации leastPing, тег без Alive-результата не выбирается.
- Перед Add проверено: тег попадает только в FOREIGN_BALANCER, стратегия leastPing, override отсутствует, subjectSelector observatory включает тег.
- Исходные outbound, inbounds, routing.rules, API services и observatory не изменялись.
- Секреты не печатались и не записывались в файлы. Полный raw config оставался в памяти.
- finally и независимый watchdog удаляют только уникальный тег текущего запуска; watchdog отменён после подтверждённого удаления.

## Важный нюанс RemoveOutbound

Первый запуск использовал слишком строгий критерий: ожидал немедленного прекращения всех подключений к приёмнику. Этот критерий не прошёл, при этом inventory, конфигурация и процесс Xray уже были восстановлены. Запись сохранена в `grpc-probe-inflight-result.jsonl`.

Повторный запуск измерял время подключений после Remove. Обнаружены попытки на 0, 403 и 1007 мс после удаления. После паузы 6 секунд за следующие 36 секунд (полный период observatory 30s плюс запас) новых подключений не было. Интерпретация: завершается уже начатая проба, а новая после обновления набора outbound не запускается. Remove не следует трактовать как гарантированное прерывание уже начатых операций.

В успешном запуске observatory заметил canary примерно через 22 секунды. После удаления runtime inventory сразу вернулся к исходным четырём тегам.

## Ограничения выводов

- Прямой ObservatoryService в рабочей конфигурации отсутствует. Его GetOutboundStatus не вызывался, ObservationResult не считывался. Обнаружение canary доказано подключениями к его уникальному loopback-приёмнику, успешная проба и выбор — на изолированном экземпляре.
- Успешное соединение с реальным Foreign Host и его Bridge UUID этим экспериментом не подтверждены.
- leastLoad на рабочем DIRECT_FIRST отдельно не проверялся; как и поведение существующих клиентских сессий после Remove.
- Runtime gRPC-клиент внутри Go-агента, HTTP Add/Remove, desired state, восстановление после рестарта и mTLS ещё не реализованы.
- Динамические теги отсутствуют в базовом /internal/get-config: inventory нужно читать из Xray отдельно.

## Воспроизведение

Скрипт `scripts/xray-grpc-probe.js` использует только встроенные модули Node.js и установленный Xray. По умолчанию выполняется read-only preflight. Явный `--apply` запускает обратимый сценарий на подходящем тестовом стенде; другой профиль отвергается проверками.

```sh
docker exec -i remnawave-node node - < scripts/xray-grpc-probe.js
docker exec -i remnawave-node node - --apply < scripts/xray-grpc-probe.js
```

Запись успешного запуска: `grpc-probe-result.jsonl`. Временные canary, loopback-серверы и изолированный Xray после успешного запуска удалены/завершены. Итоговая проверка подтвердила неизменность базовой конфигурации, исходного runtime inventory и рабочего процесса Xray.

## Исходники проверенной версии

- [Xray CLI: AddOutbound](https://github.com/XTLS/Xray-core/blob/v26.6.27/main/commands/all/api/outbounds_add.go)
- [HandlerService: Add, Remove, List](https://github.com/XTLS/Xray-core/blob/v26.6.27/app/proxyman/command/command.go)
- [Observatory: обновление списка и выполнение проб](https://github.com/XTLS/Xray-core/blob/v26.6.27/app/observatory/observer.go)
- [leastPing: выбор только Alive-кандидата](https://github.com/XTLS/Xray-core/blob/v26.6.27/app/router/strategy_leastping.go)
