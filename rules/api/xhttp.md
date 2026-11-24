# Extended XHTTP contract

Outbound.xhttp.extra carries validated normalized XHTTP options to the agent. Older payloads without extra remain valid. Update Agent before Backend, so an old Agent never silently drops new fields. No database migration is needed: encrypted template/payload JSON already preserves the new property.

Profile xhttpSettings.extra provides non-base transport options; Remnawave Host xhttpExtraParams replaces it when specified. Host/path/mode remain outer settings (public Host host/path overrides apply). Headers follow the selected extra object. Numeric ranges accept an integer or a decimal/range string. Defaults, placement constraints, table aliases and xmux follow the pinned Xray compiler. Unknown or invalid active options are rejected with a sanitized error.

Supported: padding and obfuscation, headers, session ID tables/length/placement, sequence placement, uplink method/data/chunk controls, POST sizes/intervals/buffering, stream duration, header limits and XHTTP xmux. An independent downloadSettings stream is not implemented and remains an explicit error; it is never ignored. Host-level mux/sockopt/masks/custom JSON templates remain outside this change. xrayJsonTemplateUuid stays blocked with host_json_template_not_supported.

The canonical unit test compares native protobuf output with the installed Xray convert pb command. An isolated native integration test requires HTTP 204 through a dynamic VLESS XHTTP TLS outbound with advanced options and leastPing selection, then removes it.

Sources: https://github.com/XTLS/Xray-core/blob/v26.6.27/transport/internet/splithttp/config.proto and https://github.com/XTLS/Xray-core/blob/v26.6.27/infra/conf/transport_internet.go .
