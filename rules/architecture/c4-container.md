# C4 Container

Контейнеры и связи текущей реализации; будущие компоненты исключены.

```mermaid
C4Container
  System_Boundary(system, "Routing Agent") {
    Container(agent, "agent", "Go / net/http / Docker Compose", "Аутентификация и сводка конфигурации")
  }
  System_Ext(panel, "Routing Panel", "Другой репозиторий")
  System_Ext(node, "Remnawave Node 2.8.0", "Внутренний HTTP API")
  Rel(panel, agent, "GET /v1/discovery", "HTTP loopback / Bearer")
  Rel(agent, node, "GET /internal/get-config", "Abstract Unix socket / token")
```
