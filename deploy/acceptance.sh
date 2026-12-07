#!/usr/bin/env bash
set -euo pipefail
# 在 Linux 验收机运行；临时凭据仅用于 loopback 服务。
repo=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$repo"
for tool in go curl python3; do command -v "$tool" >/dev/null; done
work=$(mktemp -d)
chmod 700 "$work"
server_pid=''
cleanup() { if [[ -n "$server_pid" ]]; then kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true; fi; echo "验收证据保留于 $work"; }
trap cleanup EXIT
go test ./...
go vet ./...
go build -o "$work/agent" ./cmd/agent
go build -o "$work/server" ./cmd/server
go build -o "$work/updater" ./cmd/updater
"$work/agent" --diagnose | tee "$work/diagnose.json"
if [[ ${PROBE_EBPF:-0} == 1 ]]; then "$work/agent" --probe-ebpf | tee "$work/probe.json"; fi
if [[ ${BUILD_WEB:-0} == 1 ]]; then (cd web && npm ci && npm run build); fi
python3 - "$work" <<'PY'
import json,secrets,sys,pathlib
p=pathlib.Path(sys.argv[1]); admin=secrets.token_hex(32); agent=secrets.token_hex(32)
(p/'credentials.json').write_text(json.dumps({'admin_token':admin,'agents':{'acceptance':agent}}))
(p/'admin.header').write_text('Authorization: Bearer '+admin)
(p/'agent.header').write_text('Authorization: Bearer '+agent)
PY
chmod 600 "$work"/*header "$work/credentials.json"
port=${ACCEPTANCE_PORT:-18080}
base="http://127.0.0.1:$port"
"$work/server" --listen "127.0.0.1:$port" --credentials-file "$work/credentials.json" --db "$work/events.db" >"$work/server.log" 2>&1 &
server_pid=$!
for attempt in {1..50}; do
  kill -0 "$server_pid"
  if curl -fsS "$base/readyz" >"$work/ready.json"; then break; fi
  sleep 0.2
done
curl -fsS "$base/healthz"
curl -fsS "$base/readyz"
[[ $(curl -s -o /dev/null -w '%{http_code}' "$base/api/v1/events") == 401 ]]
for attempt in 1 2; do
  curl -fsS -H @"$work/agent.header" -H 'Content-Type: application/json' -d '{"events":[{"id":"acceptance-once","kind":"acceptance","payload":{"verified":true}}]}' "$base/api/v1/agent/events"
done
curl -fsS -H @"$work/admin.header" "$base/api/v1/events?host_id=acceptance" >"$work/events.json"
python3 - "$work/events.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert len(d['items'])==1, d
assert d['items'][0]['payload']['verified'] is True
PY
curl -fsS -H @"$work/admin.header" "$base/api/v1/stats" >"$work/stats.json"
echo '基础验收通过；未下发或执行真实升级。'
