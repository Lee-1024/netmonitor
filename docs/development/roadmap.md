# 开发路线与任务台账

设计基准：2026-12-04。所有任务当前未开始。先完成可验证闭环，再扩展协议和兼容范围；不根据未经测量的假设承诺工期或主机容量。

## M0：工程、身份与契约

- [ ] F01 建立 Go 工程与进程身份键。文件：go.mod、internal/identity/process.go 及测试。拒绝 PID 重用串联；详见首批计划。
- [ ] F02 建立事件信封与校验。文件：internal/contract/event.go 及测试。固定 schema_version、事件 ID、主机/启动/Agent 实例标识、序号和双时间戳。
- [ ] F03 固定开发工具链与工程入口。文件：cmd/*/main.go、web/package.json、web/package-lock.json、deploy/compose.yaml、docs/runbooks/development.md。核实版本后创建 Next.js 工程；支持健康端点和干净停止，不加载假采集器。
- [ ] F04 定义传输与管理契约。文件：api/proto/telemetry.proto、api/proto/control.proto、api/openapi/openapi.yaml。覆盖批量确认、健康、能力、查询、发布任务，生成代码可重复。
- [ ] F05 增加持续检查。文件：.github/workflows/ci.yml、web/package.json。执行 Go 测试/vet、前端类型检查/测试/构建；Linux 特权测试单独运行。

出口：身份与事件契约经过测试，服务可运行，前端可构建，生成契约无漂移。F03 依赖 F01；F04 依赖 F02；F05 依赖 F03/F04。

## M1：采集底座与第一个真实连接

- [ ] C01 能力探测与模块状态。文件：internal/collector/capability.go、internal/collector/backend.go。区分不支持、无权限、加载失败；记录 BTF/架构/helper/挂载点，禁止仅靠版本字符串判定。
- [ ] C02 进程生命周期。文件：bpf/process.bpf.c、internal/collector/process.go、internal/agent/process_store.go。启动快照加执行/退出事件，处理父进程消失和 PID 重用。
- [ ] C03 TCP 生命周期。文件：bpf/tcp.bpf.c、internal/collector/tcp.go、internal/agent/connections.go。关联 connect/accept/状态、失败和关闭；短命 curl 及入站请求可追溯。
- [ ] C04 UDP、IPv6 与命名空间。文件：bpf/udp.bpf.c、internal/collector/udp.go、internal/agent/flows.go。UDP 超时流、未知方向、本机双方关系和网络命名空间隔离。
- [ ] C05 流量及补充包视角。文件：bpf/traffic.bpf.c、internal/collector/traffic.go。区分应用字节/网络字节，未建立连接流量保留未知进程，防止 loopback 重复统计。
- [ ] C06 DNS 与域名证据。文件：internal/agent/dns/parser.go、cache.go、evidence.go。UDP/TCP、TTL、CNAME、共享 IP、缓存与解析失败，域名多候选和来源字段齐全。

依赖：C01 ← M0，C02 ← C01，C03 ← C02，C04/C05 ← C03，C06 ← C04。出口：Ubuntu 20.04 / 5.4.0-216-generic 上通过真实通信场景，其他环境只标未验证。

## M2：持久化、中央接入与查询

- [ ] D01 有界磁盘队列。文件：internal/spool/queue.go、recovery.go。掉电恢复、容量限制、事件优先级和损失计数。
- [ ] D02 mTLS 上传与身份。文件：internal/transport/client.go、internal/server/ingest/service.go。身份绑定、批量确认、退避重试、证书轮换和撤销；不因未落盘就确认成功。
- [ ] D03 幂等存储与时间桶。文件：internal/storage/events.go、flows.go、deploy/migrations/。重试不重复累加，不能依靠 ClickHouse 后台合并才得到正确结果。
- [ ] D04 查询 API 与权限。文件：internal/server/query/、internal/server/auth/。时间限制、过滤白名单、游标分页、管理员/分析员/只读及导出审计。
- [ ] D05 主机健康和配置。文件：internal/server/hosts/、internal/agent/config.go。模块能力、版本、损失计数、时钟偏差、配置版本与校验。

依赖：D01 ← F02；D02 ← D01/F04；D03 ← D02；D04/D05 ← D03。出口：真实 Agent 到中央查询闭环，断网与重试验收通过。

## M3：管理端与基础可观测性

- [ ] U01 布局、认证与统一筛选。文件：web/src/app/、web/src/lib/api.ts、web/src/components/。使用生成类型、统一时区和 URL 筛选状态，错误/无权限/未知状态不同显示。
- [ ] U02 总览、主机及进程详情。文件：web/src/features/hosts/、processes/、overview/。连接上下钻保留时间窗，显示父子链和能力缺口。
- [ ] U03 通信与 DNS 查询。文件：web/src/features/connections/、dns/。入站/出站/未知方向、服务端分页、域名证据和流量统计口径。
- [ ] U04 实时状态与部署代理。文件：web/src/lib/events.ts、deploy/proxy/。SSE 断线恢复、直接路由 Go、流式代理配置与会话权限。

依赖：U01 ← F03/D04；U02/U03 ← U01/D05；U04 ← U02。出口：使用真实数据完成 curl 与入站访问追溯，生产模式无模拟数据。

## M4：远程升级（第一阶段发布的必备条件）

- [ ] R01 制品与信任。文件：internal/updater/manifest.go、verify.go、internal/server/releases/。架构/兼容声明/文件摘要、离线导入、独立签名和可信公钥轮换。
- [ ] R02 本地事务更新器。文件：cmd/updater/main.go、internal/updater/transaction.go、journal.go、health.go。下载/校验期间旧版运行，限制解压路径，原子切换、健康验证、回滚、重启恢复。
- [ ] R03 任务控制协议。文件：internal/updater/control.go、internal/server/upgrades/。主动领取、有效期、幂等、维护窗口、离线与远程确认状态。
- [ ] R04 灰度与批次编排。文件：internal/server/upgrades/scheduler.go。并发限制、失败阈值暂停、暂停取消语义、重试和显式回滚。
- [ ] R05 升级管理页面。文件：web/src/features/upgrades/。版本分布、目标预览、逐机阶段/错误/审计、批次操作与权限。
- [ ] R06 安装包与更新器恢复。文件：deploy/packages/、deploy/systemd/、docs/runbooks/upgrade.md。首次安装 updater，独立更新器发布策略、旧配置/队列兼容和人工恢复手册。

依赖：R01 ← D02/D04；R02 ← R01/D01；R03 ← R02/F04；R04 ← R03；R05 ← R04/U01；R06 ← R02/R04。出口：升级成功、失败回滚和断电恢复全部通过；不承诺无损热升级。

## M5：跨发行版验收与第一阶段发布

- [ ] V01 兼容矩阵及安装测试。文件：tests/compat/matrix.yaml、docs/runbooks/compatibility.md。以发行版完整版本、完整内核、架构、Agent 版本记录结果。
- [ ] V02 故障与容量测试。文件：tests/integration/、tests/e2e/、docs/runbooks/capacity.md。覆盖队列溢出、数据库故障、网络中断、连接压力和磁盘压力。
- [ ] V03 发布与运维说明。文件：docs/runbooks/install.md、backup-restore.md、troubleshooting.md。含证书、保留策略、备份恢复、升级、权限和限制。

依赖：M1/M2/M3/M4 全部完成后才能通过 M5。首轮矩阵包含现有 5.4 主机、Ubuntu 22.04、一个 RPM 系发行版及 ARM64 环境；具体镜像在开测前固定，未实际测试的系统不标正式支持。其他候选发行版持续增加。

## M6：第二阶段——协议与网络质量

- [ ] P01 明文 HTTP/1 重组与解析：internal/protocol/http1/；拆包、复用、截断和内存上限。
- [ ] P02 HTTP/2 与 gRPC：internal/protocol/http2/、grpc/；HPACK、stream_id、trailers、长流、丢失后状态失效。
- [ ] P03 网络质量：internal/collector/quality.go；区分 RTT、连接耗时、请求耗时、重传及 reset。
- [ ] P04 请求页面与拓扑：internal/server/topology/、web/src/features/requests/、topology/；单端未知远程进程，代理/NAT 证据不覆盖观测地址。

依赖：M5 → P01 → P02；P03 ← M5；P04 ← P02/P03。出口：请求解析与资源上限测试通过，无法还原的请求明确标记不完整。

## M7：第三阶段——增强能力

- [ ] A01 TLS 探针与运行时矩阵：internal/collector/tls/、tests/compat/tls/。
- [ ] A02 OpenTelemetry 接入：internal/server/otel/，保留数据来源及去重/关联策略。
- [ ] A03 受控抓包与正文：internal/agent/capture/，目标/时限/长度/权限/脱敏/审计。
- [ ] A04 威胁情报与行为规则：internal/server/rules/、web/src/features/alerts/，证据来源、情报时效和规则版本。

依赖：M6。各工作包实施前单独展开计划与兼容用例；不包含自动阻断、操作系统升级或 Kubernetes 集成。

## 设计覆盖核对

| 设计范围 | 工作包 |
|---|---|
| 进程/连接/流量/域名 | C01–C06 |
| 可靠上传、身份和存储 | F01–F04、D01–D05 |
| React/Next.js 管理界面 | U01–U04、R05、P04 |
| 远程升级及恢复 | R01–R06 |
| 跨 Linux 兼容、安装与运维 | C01、R06、V01–V03 |
| HTTP/gRPC 和网络质量 | P01–P04 |
| TLS、调用链、安全扩展 | A01–A04 |
