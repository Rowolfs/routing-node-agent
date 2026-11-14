# Backyard Routing — Node Agent

Начальный диагностический агент для Remnawave Node **2.8.0**. Читает балансировщики, selectors и имена статических outbound через внутренний config API. Изменение Xray через gRPC пока не реализовано.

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
