#!/usr/bin/env bash
set -euo pipefail
umask 077

cd -- "$(dirname -- "$0")/.."
# 指定服务器地址时允许直接通过 HTTP 访问。本机 Nginx 代理时可省略地址。
host=${1:-}
if [[ $EUID -ne 0 ]]; then
  echo '请以 root 运行此脚本，Agent 需要加载 eBPF 探针。' >&2
  exit 1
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
  if [[ -n "$host" ]]; then
    config_args+=(--listen "0.0.0.0:${PORT:-8080}")
  elif [[ -n "${PORT:-}" ]]; then
    config_args+=(--listen "127.0.0.1:$PORT")
  fi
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

startup_config=$(./bin/server "${config_args[@]}" --local-agent-token-output "$work/agent.token")
mapfile -t startup_fields <<< "$startup_config"
agent_host=${startup_fields[0]}
listen=${startup_fields[1]}
port=${listen##*:}
if [[ "$port" == 0 ]]; then
  echo '一键启动需要在 server.listen 中指定固定端口。' >&2
  exit 1
fi
connect_host=${listen%:*}
case "$connect_host" in
  ''|0.0.0.0) connect_host=127.0.0.1 ;;
  '[::]') connect_host='[::1]' ;;
esac
agent_url="http://$connect_host:$port"
url="http://${host:-$connect_host}:$port"
spool_dir=${SPOOL_DIR:-}
if [[ -z "$spool_dir" ]]; then
  # 按 Agent 使用的身份匹配旧队列，可继续上传尚未确认的事件。
  identity=$(printf '%s\n%s' "$agent_url" "$agent_host")
  if [[ -f data/spool/.identity && $(<data/spool/.identity) == "$identity" ]]; then
    spool_dir=data/spool
  else
    spool_key=$(printf '%s' "$identity" | sha256sum)
    spool_dir="data/spool-dev/${spool_key%% *}"
  fi
fi
./bin/server "${config_args[@]}" --web-dir web/dist --tls-cert= --tls-key= --secure-cookie=false &
server_pid=$!
./bin/agent --run --server "$agent_url" --allow-insecure-http \
  --host-id "$agent_host" --token-file "$work/agent.token" --spool-dir "$spool_dir" &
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
