# C4 Component — обратимый gRPC-прототип

Временный тестовый контур scripts/xray-grpc-probe.js внутри существующего remnawave-node; постоянный HTTP-сервис агента остаётся read-only.

```mermaid
C4Component
  Container_Boundary(probe, "Временный процесс Node.js: xray-grpc-probe.js") {
    Component(orchestrator, "main / liveCanary / isolatedPositive", "Node.js", "Проверки, Add/Remove, измерения и восстановление baseline")
    Component(canary, "Отвергающий приёмник", "net.Server / loopback", "Закрывает TCP-соединения; считает попытки observatory")
    Component(healthy_http, "HTTP 204", "http.Server / loopback", "Успешная проба только изолированного ядра")
  }
  Container_Ext(cli, "Xray CLI", "Xray 26.6.27 / краткоживущие процессы", "Клиент StatsService, HandlerService и RoutingService")
  Container_Ext(live_core, "Рабочий Xray", "Xray 26.6.27 / существующий процесс", "Рабочая маршрутизация и observatory с периодом 30s")
  Container_Ext(test_core, "Изолированный Xray", "Тот же бинарник / временный процесс", "Положительный leastPing-тест на отдельном сокете")
  Container_Ext(watchdog, "Cleanup watchdog", "Node.js / временный процесс", "Удаляет только уникальный тестовый тег через 180s при прерывании")
  System_Ext(remnawave, "Remnawave Node 2.8.0", "Внутренний источник базовой конфигурации")
  Rel(orchestrator, remnawave, "Читает get-config", "HTTP / abstract Unix socket / token")
  Rel(orchestrator, cli, "Запускает API-команды; outbound передаёт в stdin", "child_process.spawnSync")
  Rel(cli, live_core, "Stats, List, Add, Remove, GetBalancerInfo", "gRPC / рабочий abstract Unix socket")
  Rel(cli, test_core, "Stats, List, Add, Remove, GetBalancerInfo", "gRPC / отдельный abstract Unix socket")
  Rel(live_core, canary, "Пробует динамический VLESS canary", "TCP / loopback; успешный handshake невозможен")
  Rel(test_core, healthy_http, "Пробует динамический freedom outbound", "HTTP / loopback / 204")
  Rel(orchestrator, test_core, "Запускает и завершает после проверки", "child_process.spawn / signals")
  Rel(orchestrator, watchdog, "Запускает; отменяет после подтверждённого удаления", "child_process.spawn / SIGTERM")
  Rel(watchdog, cli, "Вызывает RemoveOutbound для своего тега", "child_process.spawnSync")
```
