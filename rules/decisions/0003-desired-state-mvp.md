# 0003. Desired state, ownership и отдельные подтверждения

- Контекст: нужно управлять динамическими outbound и восстанавливать их без перезапуска рабочего Xray.
- Решение: Backend хранит назначения и возрастающую ревизию на RunNode в PostgreSQL. Агент забирает полный desired state, атомарно сохраняет его локально и каждые 5s сверяет native gRPC inventory. До Add сохраняется ownership receipt; runtime hash проверяется после Add и до Remove. Статические и неизвестные outbound не меняются.
- Удаление: durable tombstone в БД; окончательное подтверждение только по актуальному полному отчёту без оставшейся ownership-записи и без тега в фактическом runtime inventory.
- Безопасность: Bridge UUID/payload/templates шифруются AES-GCM с AAD, master-key вне БД. Локальный журнал агента — каталог 0700, файл 0600. Admin Basic Auth не открывает Agent API; мутации требуют CSRF header и проверки Origin.
- Отказы: агент продолжает последнюю принятую ревизию без Backend. Ошибка Remnawave не заменяет inventory пустым списком. Для leastPing/leastLoad тег должен попадать в observatory.subjectSelector. При изменении selectors небезопасные управляемые теги снимаются и назначение блокируется. Applied не означает доступность upstream.
- Транспорт: на текущем стенде Backend/Agent соединяются через loopback; удалённые HTTP endpoints запрещены до mTLS. Один зарегистрированный агент задаётся NODE_ID; остальные RunNodes видны в inventory, но без агента назначения запрещены.
- Ограничения: поддержан нормализованный VLESS TCP TLS/Reality и базовый XHTTP TLS/Reality. Неизвестные mux/sockopt/masks/templates и расширенные XHTTP параметры показываются как неподдержанные. Ansible и mTLS — следующие этапы.
