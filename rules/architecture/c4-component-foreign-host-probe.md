# C4 Component — проверка Foreign Host

Временный тестовый контур scripts/foreign-host-probe.js; учётные данные поступают через stdin, рабочий Xray доступен только для чтения baseline.

```mermaid
C4Component
  Person(operator, "Оператор", "Передаёт клиентские outbound через stdin")
  Container_Boundary(probe, "Временный процесс Node.js: foreign-host-probe.js") {
    Component(runner, "main", "Node.js", "Запуск, Add/Remove на временном ядре, проверки и очистка")
    Component(socks_http, "socksHTTP", "net.Socket / SOCKS5", "HTTP generate_204 через отдельный SOCKS inbound и leastPing")
    Component(observer_client, "observation", "node:http2 / gRPC / protobuf", "Читает GetOutboundStatus временного ядра")
  }
  Container_Ext(cli, "Xray CLI", "Xray 26.6.27", "Клиент Stats, List, Add, Remove и GetBalancerInfo")
  Container_Ext(test_core, "Тестовый Xray", "Тот же бинарник / временный процесс", "Отдельные API, SOCKS, leastPing и observatory")
  Container_Ext(live_core, "Рабочий Xray", "Существующий процесс", "Runtime inventory и идентичность процесса проверяются без изменений")
  System_Ext(remnawave, "Remnawave Node 2.8.0", "Источник базовой конфигурации")
  System_Ext(foreign, "Foreign Hosts", "Внешние VLESS endpoints")
  System_Ext(probe_url, "www.gstatic.com", "HTTP generate_204")
  Rel(operator, runner, "Передаёт параметры; секреты не записываются", "stdin / JSON")
  Rel(runner, remnawave, "Читает базовую конфигурацию до и после теста", "HTTP / abstract Unix socket")
  Rel(runner, cli, "Запускает RPC-команды", "child_process / stdin")
  Rel(cli, live_core, "Читает inventory", "gRPC / рабочий abstract Unix socket")
  Rel(cli, test_core, "Stats, List, Add, Remove, GetBalancerInfo", "gRPC / отдельный abstract Unix socket")
  Rel(runner, test_core, "Запускает и завершает; временный конфиг без учётных данных", "child_process / signals")
  Rel(runner, socks_http, "Запускает проверку доступного кандидата", "Вызов функции")
  Rel(socks_http, test_core, "Передаёт HTTP-запрос", "SOCKS5 / loopback")
  Rel(observer_client, test_core, "Читает результат и ошибку пробы", "ObservatoryService / gRPC / abstract Unix socket")
  Rel(test_core, foreign, "Выполняет VLESS-подключение с Bridge User", "TCP / Reality или TLS")
  Rel(foreign, probe_url, "Передаёт HTTP-запрос", "HTTP")
```
