#!/usr/bin/env bash
set -euo pipefail
umask 077

cd -- "$(dirname -- "$0")/.."
# 指定服务器地址时允许直接通过 HTTP 访问。本机 Nginx 代理时可省略地址。
host=${1:-}
port=${PORT:-8080}
if [[ $EUID -ne 0 ]]; then
  echo '请以 root 运行此脚本，Agent 需要加载 eBPF 探针。' >&2
  exit 1
fi
listen="127.0.0.1:$port"
url="http://127.0.0.1:$port"
if [[ -n "$host" ]]; then
  listen="0.0.0.0:$port"
  url="http://$host:$port"
fi

# 首次启动生成凭据，后续启动复用现有文件和数据库。
if [[ ! -e secrets ]]; then
  go run ./cmd/init-config --dir secrets
fi
if [[ ! -r secrets/credentials.json ]]; then
  echo '无法读取 secrets/credentials.json，请检查现有配置目录。' >&2
  exit 1
fi
agent_host=$(python3 - <<'PY'
import json
from pathlib import Path

token = Path('secrets/agent.token').read_text().strip()
agents = json.loads(Path('secrets/credentials.json').read_text())['agents']
matches = [host for host, value in agents.items() if token and value == token]
if len(matches) != 1:
    raise SystemExit('secrets/agent.token 必须匹配唯一的已配置主机。')
print(matches[0])
PY
)

(cd web && npm ci && npm run build)
mkdir -p bin
go build -o bin/server ./cmd/server
go build -o bin/agent ./cmd/agent

server_pid=''
agent_pid=''
cleanup() {
  local pid
  for pid in "$agent_pid" "$server_pid"; do
    [[ -z "$pid" ]] || kill "$pid" 2>/dev/null || true
  done
  wait || true
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

./bin/server --listen "$listen" --credentials-file secrets/credentials.json \
  --db data/netmonitor.db --web-dir web/dist &
server_pid=$!
# Agent 的心跳与上传会重试，始终通过回环访问同机管理端。
./bin/agent --run --server "http://127.0.0.1:$port" --allow-insecure-http \
  --host-id "$agent_host" --token-file secrets/agent.token --spool-dir data/spool &
agent_pid=$!
printf '管理页面 %s\n管理员令牌文件 %s/secrets/admin.token\n' "$url" "$PWD"
if wait -n "$server_pid" "$agent_pid"; then
  echo 'Server 或 Agent 已退出，正在停止另一进程。' >&2
  exit 1
else
  status=$?
  echo "Server 或 Agent 异常退出（状态 $status），请查看上方日志。" >&2
  exit "$status"
fi
