#!/usr/bin/env bash
set -euo pipefail
umask 077

cd -- "$(dirname -- "$0")/.."
# 传入服务器 IP 或域名时，使用 HTTPS 提供远程页面访问。
host=${1:-}
port=${PORT:-8080}
listen="127.0.0.1:$port"
url="http://127.0.0.1:$port"
tls=()
if [[ -n "$host" ]]; then
  listen="0.0.0.0:$port"
  url="https://$host:$port"
  tls=(--tls-cert secrets/tls-cert.pem --tls-key secrets/tls-key.pem)
fi

# 首次启动生成凭据，后续启动复用现有文件和数据库。
if [[ ! -e secrets ]]; then
  go run ./cmd/init-config --dir secrets --tls-names "localhost,127.0.0.1${host:+,$host}"
fi
if [[ ! -r secrets/credentials.json ]]; then
  echo '无法读取 secrets/credentials.json，请检查现有配置目录。' >&2
  exit 1
fi
if [[ -n "$host" ]] && [[ ! -r secrets/tls-cert.pem || ! -r secrets/tls-key.pem ]]; then
  echo '远程访问需要 secrets/tls-cert.pem 和 secrets/tls-key.pem。' >&2
  exit 1
fi

(cd web && npm ci && npm run build)
mkdir -p bin
go build -o bin/server ./cmd/server

printf '管理页面 %s\n管理员令牌文件 %s/secrets/admin.token\n' "$url" "$PWD"
exec ./bin/server --listen "$listen" --credentials-file secrets/credentials.json \
  --db data/netmonitor.db --web-dir web/dist "${tls[@]}"
