#!/bin/sh
# Run from the agent repository as the user that owns its Compose deployment.
set -eu
umask 077
settings=${1:?Usage: sh scripts/enroll.sh /path/to/backyard-agent.json}
python3 - "$settings" <<'PY'
import json,os,pathlib,re,sys,urllib.parse
v=json.loads(pathlib.Path(sys.argv[1]).read_text())
u=urllib.parse.urlsplit(v.get('panel_url',''))
if v.get('version')!=1 or not re.fullmatch(r'[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}',v.get('node_id','')) or not re.fullmatch(r'[0-9a-f]{64}',v.get('agent_token','')):
    raise SystemExit('Invalid enrollment settings')
if u.scheme!='https' or not u.hostname or u.username or u.password or u.path not in ('','/') or u.query or u.fragment or not re.fullmatch(r'https://[A-Za-z0-9.:[\]_-]+/?',v['panel_url']):
    raise SystemExit('Verified HTTPS panel URL required')
# Do not attach an existing ownership journal to a different node.
env=pathlib.Path('.env');text=env.read_text() if env.exists() else pathlib.Path('.env.example').read_text()
old=dict(line.split('=',1) for line in text.splitlines() if '=' in line and not line.startswith('#'))
if (pathlib.Path(old.get('STATE_DIR','.state'))/'state.json').exists() and old.get('NODE_ID')!=v['node_id']:
    raise SystemExit('Existing journal belongs to another node; use a separate deployment directory')
updates={'NODE_ID':v['node_id'],'PANEL_URL':v['panel_url'].rstrip('/'),'LOCAL_UID':str(os.getuid()),'LOCAL_GID':str(os.getgid())}
lines=[];seen=set()
for line in text.splitlines():
    key=line.split('=',1)[0].strip()
    if key in updates:line=key+'='+updates[key];seen.add(key)
    lines.append(line)
lines.extend(k+'='+val for k,val in updates.items() if k not in seen)
secrets=pathlib.Path('.secrets');secrets.mkdir(mode=0o700,exist_ok=True);secrets.chmod(0o700)
token=secrets/'agent-token';temporary=secrets/'.agent-token.enroll';temporary.write_text(v['agent_token']+'\n');temporary.chmod(0o600);temporary.replace(token)
env.write_text('\n'.join(lines)+'\n');env.chmod(0o600)
print('Enrollment installed. Run: docker compose up -d --build --wait')
PY
