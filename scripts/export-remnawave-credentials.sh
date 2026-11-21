#!/bin/sh
set -eu
umask 077
destination=${1:-.secrets}
container=${2:-remnawave-node}
mkdir -p "$destination"
chmod 700 "$destination"
temporary=$(mktemp "$destination/.remnawave.XXXXXX")
trap 'rm -f "$temporary"' EXIT HUP INT TERM
# s6 creates these values at runtime; plain docker exec does not inherit them.
# Never print this JSON or export the full raw Xray config.
docker exec "$container" node -e '
const fs=require("fs");
const read=name=>fs.readFileSync("/run/s6/container_environment/"+name,"utf8").trim();
process.stdout.write(JSON.stringify({socket:read("INTERNAL_SOCKET_PATH"),token:read("INTERNAL_REST_TOKEN"),grpc_socket:read("XTLS_API_SOCKET_PATH")}));
' > "$temporary"
python3 - "$temporary" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    credentials = json.load(f)
assert all(isinstance(credentials.get(k), str) and credentials[k] for k in ('socket', 'token', 'grpc_socket')), 'Invalid credentials'
PY
mv "$temporary" "$destination/remnawave.json"
if [ ! -s "$destination/agent-token" ]; then
    python3 -c 'import secrets; print(secrets.token_hex(32))' > "$destination/agent-token"
fi
chmod 600 "$destination/remnawave.json" "$destination/agent-token"
mkdir -p "${STATE_DIR:-.state}"
chmod 700 "${STATE_DIR:-.state}"
printf '%s\n' 'Node credentials refreshed; no Xray configuration was changed.'
