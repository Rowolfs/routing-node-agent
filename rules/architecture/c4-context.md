# C4 Context

Контекст реализованного диагностического сервиса.

```mermaid
C4Context
  Person(operator, "Администратор", "Запускает диагностический стенд")
  System(agent, "Routing Agent", "Читает базовую конфигурацию")
  System_Ext(panel, "Routing Panel", "Запрашивает сводку")
  System_Ext(node, "Remnawave Node 2.8.0", "Хранит базовую конфигурацию Xray")
  Rel(operator, agent, "Разворачивает", "SSH / Docker Compose")
  Rel(panel, agent, "Читает discovery", "HTTP loopback / Bearer")
  Rel(agent, node, "Читает get-config", "HTTP / abstract Unix socket")
```
