# Автоматический PROBE

Agent автоматически создаёт служебные объекты через gRPC. docs/examples/probe-profile-fragment.json служит справочным примером; добавлять его вручную не требуется.

```mermaid
flowchart LR
  A[Routing Agent] --> S[SOCKS 127.0.0.1:18082]
  S --> R[Служебное правило перед business rules]
  R --> B[PROBE random]
  B -->|один временный PROBE-BYR outbound| H[Выбранный Foreign Host]
  H --> G[gstatic generate_204]
  B -->|нет кандидатов| X[PROBE_BLOCK blackhole]
```

Контракт изоляции: loopback-only inbound, отдельный selector, fail-closed fallback, неизменность production selectors и маршрутов. Реализация проверяет единственного кандидата, сериализует операции и ведёт durable cleanup-журнал. Backend владеет полной routing; Remnawave интеграция остаётся GET Hosts/Nodes.

Native integration test запускает отдельный временный Xray только на машине разработки для проверки merge-fragment, Add/Remove и отсутствия fallback в обычный маршрут.
