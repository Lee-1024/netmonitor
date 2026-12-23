# Netmonitor — 0.1 TCP 闭环试用版

[开发进度、验收清单与验证记录](DEVELOPMENT.md)

Go Agent → 持久队列 → Go 管理平台 → React + TypeScript 控制台。此版前端使用 Vite 静态构建，由 Go 提供页面，部署端无需 Node.js。

## 当前范围

已实现环境/eBPF 诊断、TCP 存量与实时状态、发起/接收执行主体、入站端点、关闭摘要、本地持久队列、事件上报、主机心跳、管理查询、发布清单与单机签名升级。

已有 UDP 快照、流汇总和 UDP 53 DNS 采集。主机列表随心跳显示待上传事件数、队列占用和上限。尚需完善 DNS 关联、逐连接流量字节/重传统计、HTTP/gRPC/TLS 请求解析、拓扑/告警、完整进程启动身份、mTLS/RBAC、多节点存储、灰度批次编排、更新器自升级。这是可部署的 TCP 试用闭环，不是原设计所有阶段的完成版。

socket_token 仅是会话关联证据，不是永久唯一连接 ID；指针复用、乱序和未报告丢失仍有影响。receiver/initiator 是事件时执行主体，不保证唯一 FD 持有者。perf lost_samples 不包含所有内核丢失。入站 established 早于 accept 时不会追溯改写。

## 构建和统一验收

Go 版本见 go.mod（1.26.5）；前端使用 Node.js 22 与锁定依赖。

```bash
go test ./...
go vet ./...
go build ./...
cd web
npm ci
npm run build
cd ..
PROBE_EBPF=1 BUILD_WEB=1 bash deploy/acceptance.sh
```

脚本测试构建、诊断、授权和重传去重，升级单元测试使用隔离模拟服务，不重启真实业务。Linux 专属回滚测试在 Windows 明确跳过。交叉构建成功不代表内核/systemd 实机验收通过。

## 启动管理端

```bash
go run ./cmd/init-config --dir secrets --host-id linux-01
go build -o bin/server ./cmd/server
./bin/server --listen 127.0.0.1:8080 --credentials-file secrets/credentials.json --db data/netmonitor.db --web-dir web/dist
```

打开 http://127.0.0.1:8080，在凭据面板输入 secrets/admin.token 内容。令牌仅存当前浏览器会话。未配置 credentials-file 时只提供基础健康端点，不开放平台 API。

配置工具拒绝覆盖已存在目录。secrets/ 被 Git 忽略，含主机/管理员令牌、TLS 证书和独立发布签名密钥。不要提交这些文件。

跨主机时初始化证书须包含实际地址，或使用组织签发证书：

```bash
go run ./cmd/init-config --dir secrets --host-id linux-01 --tls-names localhost,127.0.0.1,10.54.56.88
./bin/server --listen 0.0.0.0:8080 --credentials-file secrets/credentials.json --tls-cert secrets/tls-cert.pem --tls-key secrets/tls-key.pem
```

浏览器和 Agent 必须信任证书，不跳过校验。只向受监控端分发该主机 agent.token、TLS 公共证书和 release-public.pem，不能分发管理员令牌或私钥。更多主机在 credentials.json 的 agents 映射中配置独立随机令牌，重启管理服务生效。

## 托管 Agent

```bash
go build -o bin/agent ./cmd/agent
SSL_CERT_FILE=/etc/netmonitor/ca.pem ./bin/agent --run --server https://10.54.56.88:8080 --host-id linux-01 --token-file /etc/netmonitor/agent.token --spool-dir /var/lib/netmonitor/spool
```

Linux 上需要加载 eBPF 的权限，初始安装使用 root。Agent 补充启动前已有 TCP 快照，持续采集、心跳和上传。Linux 队列使用进程锁；同一目录不能跨进程或跨主机身份复用。队列默认 64MiB，容量满时计数并限频告警。损坏队列会保留证据并阻塞上传，不静默删除。

仅可信实验环境可显式添加 --allow-insecure-http；同机开发可连接 http://127.0.0.1:8080。心跳在线不等于所有探针健康。

## 本地诊断

```bash
./bin/agent --version
sudo ./bin/agent --diagnose
sudo ./bin/agent --probe-ebpf
sudo ./bin/agent --tcp-snapshot
sudo ./bin/agent --watch-network --port 8089
sudo ./bin/agent --watch-network --local-port 8089
sudo ./bin/agent --watch-processes
sudo ./bin/agent --watch-connects
sudo ./bin/agent --watch-accepts --accept-comm server
sudo ./bin/agent --watch-tcp-accepts --accept-comm server
```

--port 匹配任一端口；--local-port 是本机端口；--remote-port 是对端端口。过滤是用户态输出过滤，不降低内核采集量。统一模式输出 tcp_state、tcp_accept 和 connection_summary，关闭摘要只描述已观测范围，没有 established 不能推断失败。accept 默认隐藏正常 EAGAIN。

## 存储与授权

试用后端 SQLite WAL/FULL 默认保留最新 100000 条事件（--max-events）。独立去重账本不随事件淘汰，最多 200 万条；达到后拒绝新增并保留 Agent 队列，需要容量迁移。不是长期无界存储。当前逐事件落盘/确认的吞吐尚未压测。

服务端从主机令牌绑定 host_id；Agent 无权查询管理接口。事务提交后才确认。界面“已保留事件”不是历史连接数；两端事件不能相加当作流量。备份应停服务后备份完整数据库或使用 SQLite backup，不忽略 WAL。

## 远程升级

首次安装见 [部署说明](deploy/README.md)。安装器部署独立 updater 和 bootstrap 回滚目录。

```bash
mkdir -p artifacts
go build -ldflags '-X netmonitor/internal/buildinfo.Version=0.1.1' -o artifacts/agent-0.1.1-amd64 ./cmd/agent
go run ./cmd/release --binary artifacts/agent-0.1.1-amd64 --private-key-file secrets/release-private.pem --version 0.1.1 --os linux --arch amd64 --url https://10.54.56.88:8080/artifacts/agent-0.1.1-amd64 > artifacts/release-0.1.1.json
```

必须在目标 Linux 架构编译，或设置 GOOS/GOARCH；不能给 Windows 二进制贴 linux 标签。--artifact-dir 默认 artifacts，仅提供文件，不列目录。

在“版本升级”导入清单，选择已有心跳且平台匹配的主机后下发。版本名称全局唯一，不同架构使用不同名称。更新器独立验证 Ed25519 签名和 SHA-256，暂存新目录、写事务日志、原子切换 current 并重启固定 netmonitor-agent 服务。失败本地回滚，控制端不可达仍能恢复；终态通过持久 outbox 重传。

健康检查目前只验证 --version 可执行及 systemd 连续存活，不代表遥测就绪。尚未实现灰度批次、更新器自升级及跨版本数据迁移；已有版本目录不覆盖。真实升级首次在隔离测试主机执行，必须验证失败回滚。

## 工程规范

关键逻辑使用中文注释。Agent/Server JSON 日志写 stderr，调试事件写 stdout；不记录凭据或请求正文。systemd 部署使用 journald。

docs/ 保留本地不再跟踪，旧历史仍含早期文档；没有重写历史。远程推送由维护者自行操作。

### 按 DNS 候选域名查询连接

连接页支持关键词包含匹配（例如 baidu），对应参数为 `dns_match=contains`。完整域名精确查询可请求 `GET /api/v1/events?kind=connection_summary&dns_domain=example.com`。查询忽略输入的大小写和末尾的点，匹配连接摘要保存的任一候选。多个域名可共享 IP，匹配仅表示存在解析证据。省略 kind 时仍查询 DNS 报文。

### 明文 HTTP 首请求预览

同机测试在仓库根目录执行 `sudo env NETMONITOR_HTTP_PREVIEW=1 bash deploy/start.sh`。脚本直接启动 Agent，无需创建 agent.env。详见[启动和验证步骤](deploy/README.md#同机测试开启-http-首请求预览)。

受管 Linux Agent 默认关闭。设置环境变量 `NETMONITOR_HTTP_PREVIEW=1` 并重启 Agent，在事件列表选择“HTTP 首请求”。仅排除与明文管理端 Host 和端口一致的请求，避免递归上报。心跳字段为 `http_preview_active`。

与 UDP 共用采集套接字，启用后可能增加丢包。启用后默认识别所有 TCP 端口，可设置 `NETMONITOR_HTTP_PORTS=80,8080,3000` 限制解析范围。支持未分片 IPv4 和无扩展头 IPv6，要求观测到 SYN 且首个 HTTP/1.x 请求头完整的连接。最多跟踪 1024 条，每条上限 8 KiB、10 秒。缺包、乱序、超限时可能没有事件。上报请求 ID、方法、Host、来源、目的、时间以及观测到的首响应状态码和头部耗时，不保存路径、查询参数、其他请求头或正文。事件不代表服务器接受请求。连接摘要可关联首请求方法和 Host。支持固定长度和 chunked 请求的串行复用，暂不解析 HTTPS。
