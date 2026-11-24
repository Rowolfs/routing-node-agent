# Owned routing controller

Desired.routing is optional for backward compatibility and credential-bearing Agent API only. A new Agent imports the Node routing once using POST /agent/v1/nodes/{id}/routing/bootstrap, then requests the persisted routing in desired state. Ordinary Report never contains raw rules or inbound users.

The controller preserves the current Node API rules before business rules, generates stable ruleTag values, creates the local SOCKS/block outbound and PROBE balancer, and restores them after core/agent restart. Configuration is compiled by the installed Xray convert pb with matching geodata before touching the router. The compiler is short-lived and opens no listeners.

The runtime full-router replacement is not transactional. A warmed independent gRPC connection and last-good compiled snapshot are retained for recovery. Unknown service tag collisions block mutation. Domain strategy stays tied to bootstrap config. Native tests verify unchanged ordinary traffic, fail-closed PROBE, invalid-config rejection and restoration after actual core restart.
