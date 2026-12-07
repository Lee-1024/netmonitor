#!/usr/bin/env bash
set -euo pipefail
umask 077

cd -- "$(dirname -- "$0")/.."
# 指定服务器地址时允许直接通过 HTTP 访问。本机 Nginx 代理时可省略地址。
host=${1:-}
port=${PORT:-8080}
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

(cd web && npm ci && npm run build)
mkdir -p bin
go build -o bin/server ./cmd/server

printf '管理页面 %s\n管理员令牌文件 %s/secrets/admin.token\n' "$url" "$PWD"
exec ./bin/server --listen "$listen" --credentials-file secrets/credentials.json \
  --db data/netmonitor.db --web-dir web/dist
