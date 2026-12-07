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
port=${ACCEPTANCE_PORT:-0}
# 回环请求直接连接测试服务，避免环境中的 HTTP 代理接管请求。
curl() { command curl --noproxy '*' --max-time 5 "$@"; }
"$work/server" --listen "127.0.0.1:$port" --credentials-file "$work/credentials.json" --db "$work/events.db" >"$work/server.log" 2>&1 &
server_pid=$!
startup_failed() {
  echo "验收服务启动失败（请求监听 127.0.0.1:$port），服务日志如下" >&2
  cat "$work/server.log" >&2
  exit 1
}
ready=0
for attempt in {1..50}; do
  kill -0 "$server_pid" 2>/dev/null || startup_failed
  # 等待本次进程报告实际监听地址，再发起就绪请求。
  listen=$(python3 - "$work/server.log" <<'PY'
import json, sys
with open(sys.argv[1], encoding='utf-8') as log:
    for line in log:
        try:
            record = json.loads(line)
        except ValueError:
            continue
        if record.get('msg') == '中央服务已启动':
            print(record['listen'])
            break
PY
  )
  if [[ -n "$listen" ]] && curl -fs "http://$listen/readyz" >"$work/ready.json"; then
    base="http://$listen"
    ready=1
    break
  fi
  sleep 0.2
done
[[ $ready == 1 ]] || startup_failed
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
