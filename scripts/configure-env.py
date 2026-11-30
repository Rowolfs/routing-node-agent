import json
import os
import re
import sys
import tempfile
from pathlib import Path
from urllib.parse import urlsplit

mode = sys.argv[1]
if mode == 'credentials':
    data = json.load(sys.stdin)
    keys = ('socket', 'token', 'grpc_socket')
    if not all(isinstance(data.get(key), str) and data[key] and '\0' not in data[key] for key in keys):
        raise SystemExit('Invalid Remnawave credentials')
    variable = 'REMNAWAVE_CREDENTIALS'
else:
    data = json.loads(Path(sys.argv[2]).read_text())
    node, token = data.get('node_id', ''), data.get('agent_token', '')
    url = data.get('panel_url', '')
    if (data.get('version') != 1
            or not re.fullmatch(r'[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}', node)
            or not re.fullmatch(r'[0-9a-f]{64}', token)):
        raise SystemExit('Invalid enrollment settings')
    if not re.fullmatch(r'https://[A-Za-z0-9.:\[\]_-]+/?', url) or not urlsplit(url).hostname:
        raise SystemExit('Verified HTTPS panel URL required')
    keys = ('version', 'node_id', 'panel_url', 'agent_token')
    variable = 'AGENT_ENROLLMENT'

value = json.dumps({key: data[key] for key in keys}, separators=(',', ':')).replace("'", "\\'")
env = Path('.env')
text = (env if env.exists() else Path('.env.example')).read_text()
obsolete = {'LOCAL_UID', 'LOCAL_GID', 'NODE_ID', 'SECRETS_DIR', 'PANEL_URL', 'SECRET_KEY_FILE', 'CONTROL_CA_FILE'}
lines = []
for line in text.splitlines():
    match = re.match(r'^\s*(?:export\s+)?([A-Z_]+)\s*=', line)
    if match and match[1] in obsolete | {variable}:
        continue
    lines.append(line)
lines.append(f"{variable}='{value}'")

with tempfile.NamedTemporaryFile(mode='w', dir=env.parent, delete=False) as temporary:
    temporary.write('\n'.join(lines) + '\n')
os.replace(temporary.name, env)
