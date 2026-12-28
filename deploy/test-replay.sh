#!/usr/bin/env bash
# 在临时容器中运行双库重放，调用者提供 Linux server.test 的路径。
set -euo pipefail
test_binary=${1:?需要 server.test 路径}
pg_image=${PG_IMAGE:-postgres:16}
ch_image=${CH_IMAGE:-clickhouse/clickhouse-server:25.8}
pg=
ch=
cleanup() {
    if [[ -n "$pg" ]]; then docker rm -fv "$pg" >/dev/null; fi
    if [[ -n "$ch" ]]; then docker rm -fv "$ch" >/dev/null; fi
}
trap cleanup EXIT
password=$(openssl rand -hex 20)
export POSTGRES_PASSWORD="$password" CLICKHOUSE_PASSWORD="$password"
pg=$(docker run --pull=never -d -p 127.0.0.1::5432 -e POSTGRES_DB=replay -e POSTGRES_PASSWORD "$pg_image")
ch=$(docker run --pull=never -d -p 127.0.0.1::9000 -e CLICKHOUSE_DB=replay -e CLICKHOUSE_USER=replay -e CLICKHOUSE_PASSWORD "$ch_image")
ready=0
for attempt in {1..60}; do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d replay >/dev/null &&
        docker exec "$ch" clickhouse-client --user replay --database replay -q 'SELECT 1' >/dev/null 2>&1; then
        ready=1
        break
    fi
    sleep 1
done
if [[ $ready != 1 ]]; then
    echo "临时数据库未就绪" >&2
    exit 1
fi
export NETMONITOR_TEST_POSTGRES_DSN="postgres://postgres:$password@$(docker port "$pg" 5432/tcp)/replay?sslmode=disable"
export NETMONITOR_TEST_CLICKHOUSE_DSN="clickhouse://replay:$password@$(docker port "$ch" 9000/tcp)/replay"
"$test_binary" -test.v -test.timeout=60s -test.run '^TestTrafficReplay$/^dual$'
