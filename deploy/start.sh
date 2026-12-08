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

config_args=()
login_hint='请使用管理端配置中的账号登录'
if [[ -f secrets/server.yaml ]]; then
  config_args=(--config secrets/server.yaml)
elif [[ -f secrets/server.yml ]]; then
  config_args=(--config secrets/server.yml)
elif [[ -f secrets/server.json ]]; then
  config_args=(--config secrets/server.json)
else
  if [[ ! -e secrets ]]; then
    go run ./cmd/init-config --dir secrets
  fi
  config_args=(--credentials-file secrets/credentials.json)
  login_hint="管理员令牌文件 $PWD/secrets/admin.token"
fi

(cd web && npm ci && npm run build)
mkdir -p bin
go build -o bin/server ./cmd/server
go build -o bin/agent ./cmd/agent

server_pid=''
agent_pid=''
work=$(mktemp -d)
cleanup() {
  local pid
  for pid in "$agent_pid" "$server_pid"; do
    [[ -z "$pid" ]] || kill "$pid" 2>/dev/null || true
  done
  wait || true
  rm -f -- "$work/agent.token"
  rmdir -- "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

agent_host=$(./bin/server "${config_args[@]}" --listen "$listen" --local-agent-token-output "$work/agent.token")
./bin/server "${config_args[@]}" --listen "$listen" --web-dir web/dist --tls-cert= --tls-key= --secure-cookie=false &
server_pid=$!
# Agent 的心跳与上传会重试，始终通过回环访问同机管理端。
./bin/agent --run --server "http://127.0.0.1:$port" --allow-insecure-http \
  --host-id "$agent_host" --token-file "$work/agent.token" --spool-dir "${SPOOL_DIR:-data/spool}" &
agent_pid=$!
printf '管理页面 %s\n%s\n' "$url" "$login_hint"
if wait -n "$server_pid" "$agent_pid"; then
  echo 'Server 或 Agent 已退出，正在停止另一进程。' >&2
  exit 1
else
  status=$?
  echo "Server 或 Agent 异常退出（状态 $status），请查看上方日志。" >&2
  exit "$status"
fi
