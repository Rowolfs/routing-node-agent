# Подготовленный профиль PROBE

Это проверенная конфигурационная предпосылка, не развёрнутая функция. docs/examples/probe-profile-fragment.json добавляется в профиль существующей RunNode. Постоянный второй Xray не требуется.

```mermaid
flowchart LR
  A[Будущий Probe Agent] --> S[SOCKS 127.0.0.1:18082]
  S --> R[Первое правило по inboundTag]
  R --> B[PROBE random]
  B -->|один временный PROBE-BYR outbound| H[Выбранный Foreign Host]
  H --> G[gstatic generate_204]
  B -->|нет кандидатов| X[PROBE_BLOCK blackhole]
```

Контракт изоляции: loopback-only inbound, отдельный selector, fail-closed fallback, неизменность production selectors и маршрутов. Будущая реализация должна проверять единственного кандидата, обеспечивать сериализацию и durable cleanup. Config Profile применяется администратором Remnawave, так как разрешённый доступ интеграции ограничен GET Hosts/Nodes.

Native integration test запускает отдельный временный Xray только на машине разработки для проверки merge-fragment, Add/Remove и отсутствия fallback в обычный маршрут.
