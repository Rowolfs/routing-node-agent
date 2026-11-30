#!/bin/sh
# Run from the agent repository.
set -eu
container=${1:-remnawave-node}
# s6 creates these values at runtime; plain docker exec does not inherit them.
credentials=$(docker exec "$container" node -e '
const fs=require("fs");
const read=name=>fs.readFileSync("/run/s6/container_environment/"+name,"utf8").trim();
process.stdout.write(JSON.stringify({socket:read("INTERNAL_SOCKET_PATH"),token:read("INTERNAL_REST_TOKEN"),grpc_socket:read("XTLS_API_SOCKET_PATH")}));
')
printf '%s\n' "$credentials" | python3 scripts/configure-env.py credentials
printf '%s\n' 'Remnawave credentials updated in .env.'
