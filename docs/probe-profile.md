# Служебный PROBE в существующем Xray

Готовый фрагмент: examples/probe-profile-fragment.json. Это дополнения к Config Profile RunNode, а не полный профиль.

1. Объект BACKYARD_PROBE_SOCKS добавить в существующий inbounds. Он слушает только 127.0.0.1:18082, UDP и sniffing отключены.
2. PROBE_BLOCK добавить в КОНЕЦ существующего outbounds: первый outbound/default не менять.
3. Правило BACKYARD_PROBE_SOCKS → PROBE поставить ПЕРВЫМ в routing.rules, перед domain/IP/default правилами.
4. PROBE добавить в существующий routing.balancers. Остальные балансировщики и rules сохранить. Observatory и API services для этого фрагмента не меняются.

PROBE-BYR- — зарезервированный prefix временных диагностических outbound. Он не совпадает с FOREIGN и DIRECT selectors текущего стенда. fallbackTag направляет пустой PROBE в отдельный blackhole и исключает случайный успех через default FOREIGN/DIRECT. Сам PROBE не использовать для обычных назначений. Стратегия random позволяет проверять Host без зависимости от результата существующего observatory/leastPing.

Постоянный VLESS outbound, Bridge UUID и параметры Foreign Host в этот фрагмент не записываются. Будущий Probe Agent добавит ровно один временный outbound с уникальным PROBE-BYR-tag и удалит его по завершении. Проверки одной RunNode сериализуются; перед запросом проверяется единственность кандидата, а очистка и восстановление после сбоев должны учитывать ownership. Рабочие outbound и пользовательские rules не меняются в процессе проверки.

Proxy GET будет идти с RunNode через этот SOCKS → выбранный Host → https://www.gstatic.com/generate_204, успех HTTP 204. TCP ping — отдельное прямое TCP-подключение RunNode к адресу:порту Host. Эти кнопки ещё не реализованы/не развёрнуты данным изменением; здесь подготовлена и проверена конфигурационная предпосылка.

Проверка: XRAY_TEST_BINARY=/path/to/installed/xray go test -race ./internal/xray -run TestNativeProbeProfileIsIsolatedAndFailsClosed -count=1. На локальной копии бинарника Remnawave Node 2.8.0 / Xray 26.6.27 прошли HTTP 204 через динамический outbound, блокировка до Add и после Remove, сохранение обычного маршрута. В тесте используются loopback HTTP target и синтетический freedom outbound только для доказательства маршрутизации. Рабочий сервер/profile не изменён, дополнительный Xray туда не установлен. Применение профиля в Remnawave может штатно перезапустить/перезагрузить ядро; это одноразовая подготовка, не действие кнопки probing.

Первичный контракт fallback: https://github.com/XTLS/Xray-core/blob/v26.6.27/app/router/balancing.go .
