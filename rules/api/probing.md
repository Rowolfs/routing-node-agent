# Автоматическая маршрутизация и probing

Backend один раз импортирует routing работающей Node в зашифрованное desired state. Дальше эта копия — источник правил и балансировщиков; изменения business routing в Remnawave автоматически её не перезаписывают. Текущие системные API rules Node сохраняются отдельно при каждом применении. Обычные пользовательские inbounds остаются под управлением Remnawave.

Agent через gRPC добавляет loopback SOCKS BACKYARD_PROBE_SOCKS на 127.0.0.1:18082, blackhole PROBE_BLOCK и служебный random-балансировщик PROBE с selector PROBE-BYR-. PROBE rule располагается перед пользовательскими rules, после защищённых API rules. Ручные дополнения Config Profile не требуются. PROBE скрыт из групп обычных назначений.

Полная замена rules/balancers через AddRule shouldAppend=false не транзакционна. Перед применением агент компилирует конфигурацию, сохраняет последнюю рабочую версию и открывает независимое recovery-соединение. При ошибке восстанавливает последнюю рабочую маршрутизацию. domainStrategy остаётся bootstrap-значением: этот RPC его не меняет.

Proxy GET добавляет ровно один временный VLESS outbound выбранного Host с Bridge UUID, проверяет выбор маршрута и обращается к https://www.gstatic.com/generate_204 через служебный SOCKS. Успех — HTTP 204; прямого fallback нет. Проверки сериализованы. После проверки outbound удаляется; ownership-журнал позволяет убрать его после сбоя процесса. TCP ping отдельно измеряет прямое TCP-соединение RunNode с адресом и портом Host, без проверки VLESS/TLS/UUID.

Результаты содержат время, длительность, HTTP status и безопасный код ошибки. Они устаревают через 10 минут, при смене параметров Host/Bridge или недоступности агента. Проверки не изменяют назначения и несохранённый черновик панели.

Перед запуском агента выполнить scripts/export-probe-runtime.sh remnawave-node .runtime. Скрипт экспортирует установленный Xray, geodata и CA bundle. Агент запускает этот бинарник только как краткоживущий конвертер xray convert pb; второй Xray-сервер не запускается. После обновления Remnawave Node повторить экспорт. preflight-routing проверяет компиляцию без изменения работающего Xray.

Нативная проверка: XRAY_TEST_BINARY=/path/to/xray go test -race ./internal/routecontrol -count=1. Она проверяет автоматическую подготовку, реальный VLESS TLS Proxy GET, отсутствие прямого fallback, удаление временного outbound, rollback и восстановление после рестарта.

Контракт: POST /v1/probes (Agent Bearer): {kind: http|tcp, outbound: приватная спецификация}; 200 ProbeResult, 409 busy, 503 setup failure.
