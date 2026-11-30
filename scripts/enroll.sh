#!/bin/sh
# Run from the agent repository.
set -eu
settings=${1:?Usage: sh scripts/enroll.sh /path/to/backyard-agent.json}
python3 scripts/configure-env.py enrollment "$settings"
printf '%s\n' 'Enrollment saved in .env. Run: docker compose up -d --build --wait'
