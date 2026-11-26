# 0005. SECRET_KEY и push через mTLS

По запросу пользователя заменяет основной onboarding 0004 (JSON download / pull) на сценарий Remnawave: в Panel задаются адрес/порт, на Agent — только SECRET_KEY. Panel инициирует mTLS, передаёт desired state, получает фактические отчёты; Agent сохраняет прежние revision guards и ownership. Диагностика использует тот же TLS transport. Существующий bootstrap/pull поддержан для обновления без отключения стенда.

Каждому RunNode выдаётся отдельный CA и пара server/client identities. CA private key уничтожается после генерации, client private key не покидает Backend, server identity включена в SECRET_KEY. Проверка сертификатов обязательна. Backend хранит транспортный материал зашифрованно, чтобы авторизованный installer мог повторно получить действующий ключ без перевыпуска. Отдельный installer Bearer не открывает Admin API и desired state. Ключи Remnawave не переиспользуются. Контракт: [agent-secret-key](../api/agent-secret-key.md).
