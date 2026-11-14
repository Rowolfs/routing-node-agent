# Backyard Routing — Node Agent

Начальный диагностический агент для Remnawave Node **2.8.0**. Читает балансировщики, selectors и имена статических outbound через внутренний config API. HTTP-сервис агента пока не предоставляет операций изменения Xray. Отдельный диагностический скрипт проверяет gRPC на установленном ядре.

Соседний репозиторий: https://github.com/Rowolfs/routing-panel

## Запуск на Linux RunNode

```sh
cp .env.example .env
sh scripts/export-remnawave-credentials.sh .secrets remnawave-node
docker compose up -d --build --wait
```

Экспорт выполняется на хосте с Docker и Python 3. Он читает только три значения runtime environment через Node.js внутри контейнера. Docker socket агенту не передаётся. Полный raw config и токены не выводятся.
Выполните экспорт повторно после пересоздания Remnawave Node: имя сокета и токен могут измениться. Агент перечитывает файл на каждый запрос; перезапуск агента не нужен. Каталог секретов монтируется целиком, чтобы атомарная замена файла была видна контейнеру.

- HTTP: `GET /healthz`, `GET /v1/discovery` (Bearer из файла agent-token).
- Адрес: `127.0.0.1:18081`.
- Compose использует host network, потому что существующая Node работает в этом namespace.
- Raw config никогда не возвращается через API. В сводке остаются только теги, selectors, strategy type, список объявленных API services, время чтения и hash routing.

## Проверки

```sh
make test compose-check
make build
```

Контракты и текущая архитектура находятся в `rules/`; план полного MVP — в `docs/mvp-plan.md`.
Сервисы слушают только 127.0.0.1. `healthz` проверяет процесс. Наличие базовой конфигурации не подтверждает доступность Xray и Foreign Nodes.
Секреты хранятся вне Git в директориях с правами 0700 и файлах 0600; UID в Compose должен совпадать с владельцем файлов.
Образы собирайте на машине разработки: тестовая RU-нода ограничена по памяти.
`make image` компилирует Linux amd64 бинарник локальным Go и упаковывает его через `Dockerfile.prebuilt` без обращения к Docker Hub. После загрузки образа на сервер используйте `docker compose up -d --no-build --wait`. Обычная сборка через основной Dockerfile требует доступа к Docker Hub.

## Обновление

Пересобрать образ и выполнить `docker compose up -d --no-build --wait` после его загрузки на целевой хост.
Для отката загрузить предыдущий образ с тем же локальным тегом и повторить команду. Перед обновлением сохраните предыдущий image ID и исходники.
Не выполняйте `docker compose down` в директории существующей Remnawave Node.

## Проверка Xray gRPC

Внутри Remnawave Node уже есть Xray CLI с gRPC-клиентом. Скрипт использует его напрямую через abstract socket; Docker socket в сервис агента не добавляется и новые зависимости не нужны.

```sh
# Только чтение: StatsService, runtime inventory и GetBalancerInfo.
docker exec -i remnawave-node node - < scripts/xray-grpc-probe.js

# Обратимый эксперимент, запускать только на согласованном стенде.
docker exec -i remnawave-node node - --apply < scripts/xray-grpc-probe.js
```

Для удалённого стенда перед `docker exec` используйте `ssh deploy@<test-host>` с сохранением перенаправления stdin из локального файла.

Сценарий --apply предназначен для проверенной конфигурации FOREIGN / FOREIGN_BALANCER с VLESS TCP Reality и concurrent observatory 30s. Он проверяет selectors и отсутствие override, добавляет клон FOREIGN с уникальным тегом и адресом локального приёмника, который отвергает все подключения. Такой outbound не становится Alive и не выбирается leastPing. Секреты клона остаются в памяти и передаются Xray CLI через stdin.

Удаление проверяется по runtime inventory сразу. Уже начатой пробе разрешается завершиться: после паузы 6 секунд проверяется отсутствие новых подключений ещё 36 секунд. Положительный сценарий Alive → выбор leastPing → Remove проверяется в отдельном временном процессе того же Xray с локальным HTTP 204, без изменения рабочего профиля.

Используются finally и независимое удаление тестового тега через 180 секунд при прерывании процесса. Временный изолированный процесс и файл его конфигурации удаляются при штатном завершении. После теста проверяются исходные теги, базовая конфигурация и идентичность процесса рабочего Xray.

Подробности и ограничения: [docs/grpc-probe.md](docs/grpc-probe.md).

## Проверка реального Foreign Host

`scripts/foreign-host-probe.js` принимает JSON с `candidates`: массив объектов `label` и `outbound` (клиентский VLESS outbound с Bridge **VLESS UUID**). UUID записи пользователя Remnawave и его VLESS UUID могут различаться.

Скрипт запускается внутри Remnawave Node и создаёт отдельный временный Xray: отдельный abstract API socket, отдельный SOCKS inbound и leastPing для каждого кандидата. Временный default outbound — blackhole, прямой обход не предусмотрен. Клиентские outbound добавляются только в этот экземпляр через gRPC stdin; файл стартовой конфигурации не содержит учётных данных. Рабочее ядро не изменяется.

Проверяются успешная проба observatory и HTTP 204 через SOCKS → leastPing → Foreign Host. ObservatoryService включается только во временном ядре; ошибки перед выводом очищаются от значений клиентских настроек. Exit code 1 означает отсутствие успешного HTTP 204 либо ошибку теста: смотрите события `foreign_host_result`, `failed` и `final_verification`.

Передавайте JSON через stdin из защищённого источника вне Git. Не помещайте токены, UUID, private keys или готовые outbound в репозиторий. После проверки скрипт удаляет временные outbound, завершает процесс и удаляет временный файл; baseline рабочего Xray проверяется повторно.
