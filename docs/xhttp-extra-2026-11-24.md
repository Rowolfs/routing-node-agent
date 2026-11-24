# Extended XHTTP — 2026-11-24

Поддержаны расширенные параметры, используемые существующими XHTTP Hosts: padding/obfs, session ID (таблица/длина/placement), sequence/uplink placement, chunk/POST sizes, интервалы/буферизация, HTTP method, stream duration и XHTTP xmux. Нормализованные options хранятся в зашифрованных payload/template и передаются в native gRPC protobuf.

Источник схемы: Xray-core v26.6.27 config.proto и infra/conf/transport_internet.go. Вложенный extra и Host override разбираются отдельно от host/path/mode. Параметры не игнорируются молча. Пользовательский xrayJsonTemplateUuid по-прежнему отклоняется; UI показывает отдельную причину. Независимый downloadSettings stream остаётся явно неподдержанным.

Проверки:
- go test -race ./... и go vet ./... в обоих репозиториях. SQL-тесты без TEST_DATABASE_URL пропускаются: SQL и схема БД не менялись.
- Native тесты выполнены с копией /usr/local/bin/xray из работающей Remnawave Node: базовый и расширенный XHTTP совпадают по protobuf-семантике с результатом штатного convert pb.
- Изолированный Xray: VLESS TCP TLS, базовый XHTTP TLS и расширенный XHTTP packet-up TLS реально передали HTTP 204 через динамический outbound; leastPing его выбрал; Remove восстановил inventory. Тест использует собственные сгенерированные сертификаты и фиктивный UUID. Рабочий Xray не меняется.
- Нормализация: Host precedence, range types, defaults, unknown/malformed params, placement/mode, xmux constraints; JSON-template Host остаётся заблокирован.
- Chromium board fixture: drag/drop, дубликаты, acknowledgement удаления, клавиатура, mobile, ошибки и безопасный вывод. Заголовок HOSTS и кнопка «Обновить 🔄️» проверены.

Обновлять Agent перед Backend. Старые payload без extra допустимы; миграция БД не требуется. Реальный Foreign HTTP-трафик с Bridge UUID не является результатом этой локальной проверки и должен оцениваться отдельно.

Стенд: Agent обновлён перед Backend, оба healthchecks успешны. Созданы image tags и закрытый backup перед обновлением. Xray не перезапускался. Прямой HTTPS к Remnawave API в момент проверки завершался connect timeout со стенда и локальной машины; поэтому повторная синхронизация и новый supported-статус реальных Hosts пока не подтверждены. Сохранённый inventory не стирается при этом отказе. После восстановления API очередная синхронизация применит новый нормализатор.
