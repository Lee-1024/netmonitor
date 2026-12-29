# 独立开发环境

使用 go.mod 指定的 Go 1.26.5、web/.nvmrc 指定的 Node 22.14.0 和随附的 npm 10.9.2。在仓库根目录执行 `node deploy/dev-init.mjs`。它只创建一次独立开发凭据，不打印令牌。请限制本机文件访问权限。

## 本机运行

```sh
npm --prefix web ci
npm --prefix web run build
go build -o bin/dev-server.exe ./cmd/server
./bin/dev-server.exe --credentials-file secrets/dev/credentials.json --db data/dev/events.db --artifact-dir data/dev/artifacts
```

访问 http://127.0.0.1:8080，填入 secrets/dev/credentials.json 的 admin_token。GET /healthz 和 /readyz 应返回 200。首次启动主机列表为空，只有接入真实 Agent 后才有数据。按 Ctrl+C 等待服务停止。前端热更新可另开终端执行 `npm --prefix web run dev`，Vite 将 /api 代理到本机 8080。

## Compose

初始化凭据后执行 `docker compose -f deploy/compose.yaml up --build --wait`。访问 http://127.0.0.1:18080。执行 `docker compose -f deploy/compose.yaml down` 停止并保留独立 SQLite 卷。此环境不使用生产数据库或采集权限。

## 前端选择

沿用 React + Vite。管理台依赖登录后的动态查询，无需服务端渲染。静态产物由 Go 同源提供，可沿用单进程部署和现有 API 代理。引入 Next.js 会增加路由迁移和构建维护成本，现阶段不引入。

### 独立 Linux 探针验收

在已核对 SSH 主机指纹的 Windows 开发机上，用 PowerShell 7 从根目录执行。测试机需具备 root 探针权限、tar、sha256sum、curl。仅在授权的测试环境运行。

```powershell
$env:GOOS = 'linux'
foreach ($arch in 'amd64','arm64') {
    $env:GOARCH = $arch
    go test -c -o "bin/collector-$arch.test" ./internal/collector
    if ($LASTEXITCODE) { throw 'collector build failed' }
    go test -c -o "bin/updater-$arch.test" ./internal/updater
    if ($LASTEXITCODE) { throw 'updater build failed' }
    go test -c -o "bin/pipeline-$arch.test" ./internal/pipeline
    if ($LASTEXITCODE) { throw 'test build failed' }
}
pwsh -NoProfile -File deploy/test-linux.ps1 -Target root@your-test-host
```

程序通过 OpenSSH 标准输入上传到独立临时目录，校验当前架构文件后运行，退出时删除测试文件。密码由 OpenSSH 在终端读取。日志写入本地 bin/linux-check.log。不会安装或重启服务。

### 独立双库重放

在有 Docker、Go、OpenSSL 及本地 PostgreSQL 和 ClickHouse 镜像的 Linux 环境，从仓库根目录运行以下命令。默认镜像为 postgres:16 和 clickhouse/clickhouse-server:25.8，可用 PG_IMAGE、CH_IMAGE 指定已有镜像。脚本不自动拉取镜像。

```sh
go test -c -o bin/server.test ./internal/server
bash deploy/test-replay.sh ./bin/server.test
```

脚本只向本机随机端口发布临时数据库，结束后清理本次容器及匿名卷。测试模拟 PostgreSQL 已分配标识、ClickHouse 已提交但确认丢失两种状态，重开后重复写入，要求查询只返回一条 77 字节的流量桶。手动提供 NETMONITOR_TEST_POSTGRES_DSN 和 NETMONITOR_TEST_CLICKHOUSE_DSN 时仅使用独立测试库，测试会建表和更新测试行。

控制台使用浏览器本地时区，事件、网络和 HTTP 页的已应用筛选写入 URL 片段。分享链接前检查关键词和主机信息。修改 OpenAPI 后运行 go run ./tools/consoletypes。浏览器验收需要 Python Playwright 和 Chromium，先构建 web 和 go build -o bin/console-check.exe ./cmd/server，再运行 python deploy/test-console.py bin/console-check.exe。测试使用独立临时库。
