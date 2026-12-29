# Netmonitor 开发与验收台账

核对日期 2026-12-29，仓库代码基线 `398efb5`。按 2026-12-04 系统设计第 4–9、12 节及本地 docs/development 下的 roadmap.md、acceptance.md 编号核对。原 docs 目录被 Git 忽略，本表保留编号及验收条件，随代码提交。

**阶段一仍在开发，尚未通过发布验收。** 37 个工作包中 21 项完成、10 项部分完成、6 项待开发。工作包大小不同，数量不能换算为完成百分比。完成按整个工作包判定，部分完成表示已有实现或验证入口，待开发表示未找到对应实现。

## 下一轮优先复查

D01 按要求保留硬断电待验收，进程强制退出恢复已通过。D03 按要求暂不启动容器，保留双库实测。下一项 R04 灰度与批次编排。以下现场复查单独跟踪。

1. C03、P01、NET01。2026-12-29 独立探针回环 GET、POST 已通过，停止时 summary_open=1 未确定归属。仍需在原业务路径验证。按主机、源端口、目标和时间对照 HTTP 事件与关闭摘要。历史样例 47562、34714 有 GET 事件但 Host 为空，34714 还显示未观测到建立。ee9e6b6 已修复缓存 60 秒到期，实机结果待补。接收时间差不能直接当作连接持续时间。
2. REL01、REL02。断网后恢复上传，核对积压、重传去重和丢弃计数。优先补齐双库实测证据。
3. P01。实机对照 curl 状态码，核对头部超限心跳计数，继续补齐连接复用和提前断开诊断。

## 工作包

| 编号 | 范围 | 状态 | 现有证据或实现入口 | 剩余工作 |
|---|---|---|---|---|
| F01 | 建立 Go 工程与进程身份键 | 完成 | 206d01f 进程键与重用测试 | — |
| F02 | 建立事件信封与校验 | 完成 | 206d01f 信封与校验测试 | 端到端传输另见 F04 |
| F03 | 固定开发工具链与工程入口 | 完成 | [独立开发入口](deploy/development.md)、TestDevelopmentLifecycle、Compose CI | 容器运行结果待 CI 确认 |
| F04 | 定义传输与管理契约 | 完成 | [v1 契约](api/README.md)、TestContract、生成漂移 CI | — |
| F05 | 增加持续检查 | 完成 | check.yml、privileged.yml、web/eventColumns.test.mjs | Linux 实测另记验收 |
| C01 | 能力探测与模块状态 | 完成 | modules.go、TestModuleLifecycle、受管心跳及失败离线上报 | 实机兼容性另见 V01 |
| C02 | 进程生命周期 | 完成 | WatchProcessLifecycle、TestProcessLifecycleIdentity、TestPrivilegedProcessLifecycle | 3188eb0 已在目标内核通过进程测试 |
| C03 | TCP 生命周期 | 完成 | TestLateEstablishedAndStaleInitiator、TestPrivilegedTCPLifecycle | 远端入站及 HTTPS 另见 NET01/02 |
| C04 | UDP、IPv6 与命名空间 | 完成 | TestUDPIsolation、TestNamespaceOwnerEvidence、TestPrivilegedUDPLifecycle | 仅观察 Agent 所在网络命名空间 |
| C05 | 流量及补充包视角 | 完成 | tcp_bytes_linux.go、TestInterfaceBucket、TestPrivilegedTCPLifecycle | 跨库重放另见 D03 |
| C06 | DNS 与域名证据 | 完成 | TestDNSStream、TestDNSProtocolIsolationAndTimeout、TestDNSCandidates | 实网 DNS 另验 |
| D01 | 有界磁盘队列 | 部分完成 | TestPriorityReserveAndReplay、TestQueueCrashRecovery 已在目标机通过 | 保留独立虚拟机硬断电验收 |
| D02 | mTLS 上传与身份 | 完成 | AgentTrust、AgentTransport、TestAgentCertificateLifecycle | 现场启用需部署 CA 与主机指纹清单 |
| D03 | 幂等存储与时间桶 | 部分完成 | TestStableBucketID、TestTrafficReplay、deploy/test-replay.sh | 双库故障重放待实测 |
| D04 | 查询 API 与权限 | 完成 | 3e1c8ab、TestRoleExportAndAudit、事件筛选白名单、角色与导出审计 | 浏览器三角色验证通过 |
| D05 | 主机健康和配置 | 完成 | TestHeartbeatClockOffset、TestPrivilegedConfigLifecycle、TestConfigLifecycle | 网络单向延迟计入估算时差 |
| U01 | 布局、认证与统一筛选 | 完成 | viewState.ts、tools/consoletypes、deploy/test-console.py | — |
| U02 | 总览、主机及进程详情 | 完成 | ProcessDetail.tsx、family_key、deploy/test-console.py | 单次展示最多 500 条并提示截断 |
| U03 | 通信与 DNS 查询 | 完成 | TestPrivilegedTCPLifecycle、deploy/test-console.py、Evidence | 历史异常另列 NET01 |
| U04 | 实时状态与部署代理 | 完成 | TestLiveProxyReconnectAndRevocation、useLiveStatus.ts、deploy/proxy/live.conf | 现场 Nginx 未切换 |
| R01 | 制品与信任 | 完成 | TestReleaseRotation、TestOfflineImport、TestUpgradeHostBindingAndTerminalStatus、[操作说明](deploy/README.md#离线发布和公钥轮换) | 真实安装兼容矩阵另见 V01 |
| R02 | 本地事务更新器 | 完成 | TestManagerRollbackAndRecovery、TestUpgradeHeartbeat、TestSpoolSelfCheck、[升级健康确认](deploy/README.md#升级健康确认) | 现场 systemd 切换另见 UP03 |
| R03 | 任务控制协议 | 完成 | TestUpgradeMigrationAndClaimRace、TestUpgradeHostBindingAndTerminalStatus、[任务控制协议](deploy/README.md#升级任务控制协议) | 现场升级及批次取消另见 UP01、UP04 |
| R04 | 灰度与批次编排 | 待开发 | — | 试点、并发、维护窗口、暂停取消、失败阈值与扩批 |
| R05 | 升级管理页面 | 部分完成 | 31f71a2 试用版发布和升级入口 | 补批次预览、逐机审计与权限 |
| R06 | 安装包与更新器恢复 | 部分完成 | deploy/install-agent.sh 与 systemd 单元 | 补 DEB、RPM、更新器自身恢复 |
| V01 | 兼容矩阵及安装测试 | 部分完成 | deploy/acceptance.sh 提供部分验证入口 | 建立完整内核和架构矩阵 |
| V02 | 故障与容量测试 | 部分完成 | 队列重试与恢复单测 | 实测断网、磁盘满、压测和容量边界 |
| V03 | 发布与运维说明 | 部分完成 | README.md 与 deploy/README.md | 补备份恢复、故障演练与发布证据 |
| P01 | 明文 HTTP/1 重组与解析 | 部分完成 | d504242、ee9e6b6、0ddbbc0、bec0830、6b7c89d、db92375 | 固定长度和分块请求串行复用已有测试，已上报双向头部超限计数，待补流水线、提前断开诊断与实机验证 |
| P02 | HTTP/2 与 gRPC | 待开发 | — | HTTP/2、HPACK、多路复用与流式 gRPC |
| P03 | 网络质量 | 部分完成 | internal/collector/summary.go 连接建立耗时 | 补 RTT、重传和 reset 分类 |
| P04 | 请求页面与拓扑 | 部分完成 | 1b789b0 HTTP 请求分析、状态码筛选、关联详情 | 补拓扑、代理证据及浏览器联调 |
| A01 | TLS 探针与运行时矩阵 | 待开发 | — | TLS 运行时探针与兼容矩阵 |
| A02 | OpenTelemetry 接入 | 待开发 | — | OpenTelemetry 接入和去重 |
| A03 | 受控抓包与正文 | 待开发 | — | 受控采样、脱敏与审计，正文保持默认关闭 |
| A04 | 威胁情报与行为规则 | 待开发 | — | 情报时效、规则版本和告警证据 |

## 验收清单

下列场景均未取得完整通过证据。单测和用户截图仅覆盖部分条件。

| 编号 | 场景 | 通过条件 | 状态 |
|---|---|---|---|
| NET01 | curl 访问受控 HTTP/HTTPS 服务 | 保留短命进程、方向、端点、结果；HTTPS 不伪造 URL 明文 | 待验收 |
| NET02 | 远端访问本机监听端口 | 关联接收进程和来源；端口未监听时保留失败流量及未知归属 | 待验收 |
| NET03 | loopback、IPv6、UDP | 两端关系正确、不重复累计；UDP 使用时间窗流 | 待验收 |
| NET04 | 进程/FD 重用、Agent 启动前已有连接 | 身份不串联，存量发现不伪造开始时间 | 待验收 |
| DNS01 | TTL、CNAME、共享 IP、缓存、DoH | 有来源及置信度，无法确定域名时显示未知 | 待验收 |
| REL01 | 网络中断、服务器重启、重复发送 | 队列恢复、至少一次投递、查询不重复累加 | 待验收 |
| REL02 | 缓存满、解析截断、事件丢失 | 资源有界，损失可见，不生成虚假完整数据 | 待验收 |
| SEC01 | 越权查询/升级、无效证书、配置修改 | 拒绝访问并审计，身份不信任自报 host_id | 待验收 |
| UP01 | 单机升级、批量灰度 | 制品校验、并发/窗口生效、逐机确认健康 | 待验收 |
| UP02 | 错误架构、签名损坏、磁盘不足 | 切换前拒绝，旧版正常运行 | 待验收 |
| UP03 | 新版崩溃、探针失效、切换中重启 | 本地恢复或回滚，中央不可达也可恢复 | 待验收 |
| UP04 | 离线、过期任务、重复任务、取消 | 正确状态与幂等，不将失联显示成功 | 待验收 |
| UI01 | 过滤下钻、分页、时区与未知值 | 筛选一致，无权限/空结果/未知/不支持区分 | 待验收 |
| L701 | HTTP 拆包、HTTP/2 多路、流式 gRPC | 关联正确、状态区分、不完整显式标记 | 待验收 |

## 变更与验证记录

- 2026-12-25 · 工作区（基于 a1f4a4c）· P01。TestHTTPResponsePreview 覆盖双向头部超限、提前 FIN 和正常响应计数。go test ./...、go vet ./... 和 Linux Agent 交叉构建通过。待实机验证心跳，状态计数不变。

- 2026-12-25 · linux-01 · PostgreSQL + ClickHouse。通过管理 API 修改端口，未重启 Agent。v1 [80,8081] 下向宿主机 8081 发一次 GET（客户端端口 58071），观测到宿主机 8081 一组、容器 80 两组，各有独立 ID 及 200 响应。多接口和 NAT 路径的观测数不能视作唯一请求数，去重仍待处理。
- v2 [8081] 心跳确认后重测（58667），仅一组，请求与 200 响应 ID 均为 c47159e6e5dc891de4b6409b33d1ae17。remote_port=8081 实库筛选通过。05:37:09 UTC 心跳及配置接口均确认 v3 恢复 [80,8081]，其余参数未变。观察期 SYN、请求、响应均从 0 增至 4，共享套接字丢包、队列丢弃均为 0。未做等负载对比，不推断长期丢包率。
- 本地重跑 TestCaptureFilter、TestCustomHTTPPorts、TestHTTPResponsePreview、TestConfigLifecycle、TestHTTPAnalysis 均通过。本轮仅验收端口热更新和入站明文请求链路，不覆盖完整 NET01。

- b9a1206 · D05。首次自动建配置，管理页按主机读写，版本冲突返回 409，事务审计，Agent 拉取落盘、热更新并心跳确认。TestConfigLifecycle 覆盖 SQLite 与 HTTP 客户端的配置读写、权限、隔离和离线缓存。Go 全量测试、vet、Linux amd64/arm64 编译及前端构建通过。PostgreSQL、浏览器及 Linux 实机切换待验收。

- 29c5d4e · P01。启用 HTTP 预览后默认全端口，支持 IPv4、无扩展头 IPv6 及可选端口白名单。TestCustomHTTPPorts 覆盖源端口 80 到服务端 8080 的双向匹配、管理端排除和 TLS 跳过。Go 全量测试、vet、Linux amd64/arm64 构建通过。实际流量开销与实机抓包待验证。

- f99180c · P01。支持分块 POST 后串行 GET，按请求 ID 验证 204 和 200 两次响应。TestChunkBoundaries 与 TestHTTPResponsePreview 覆盖分段、扩展、尾字段、正文伪请求、超限及截断。go test -count=1 ./...、go vet ./...、Linux amd64/arm64 Agent 交叉编译通过。尚未实机验证。

- 2026-12-23 · 0753ae6 · P01。修复正文误解析、未完成响应的请求 ID 被覆盖及首请求 Host 被后续请求替换。TestHTTPResponsePreview 覆盖 POST 204 后复用 GET 200、正文伪头和流水线保护。go test -count=1 ./...、go vet ./...、Linux amd64/arm64 Agent 交叉编译通过。实机复用待验收。

- 1b789b0 · P01/P04。网络 → HTTP 请求分析，默认展示最近 24 小时响应，可按主机、关键词、状态码检索并按同主机 request_id 查看请求与响应。事件检索选择 HTTP 首响应后，高级筛选支持 100–599。TestHTTPAnalysis 覆盖 ID 精确匹配、状态码组合及非法参数。go test ./... 和 web 下 npm run build 通过，仍有大包警告。未验证 ClickHouse 实库、浏览器交互和复用连接的采集准确性。

- 2026-12-21 · 7b5db38 · C06/D05/P01。现场 curl 成功返回 200、1008 字节，关键词检索只见 DNS，连接仅见历史数据。80 端口出站摘要延迟补查发起时有效的 DNS，管理端明文 80 仅排除同 Host，新增 HTTP 运行状态及入队前解析计数。TestLateDNSAfterClose 和 TestHTTPResponsePreview 覆盖延迟 DNS 与模拟握手、GET、200 响应。Go 全量测试、vet、构建、Linux amd64/arm64 交叉编译和前端构建通过。实际监听端口、抓包丢失与现场复测待确认，NET01 未通过验收。

- 2026-12-21 · 6b7c89d · P01/P04/L701。首请求和首响应通过 request_id 关联，事件页显示状态码、请求头完成至最终响应头完成的耗时。TestHTTPResponsePreview 覆盖拆包、重传、100 Continue、缺段、截断、超限、超时、端口复用和零耗时。Windows 下 go test -count=1 ./...、go vet ./...、go build ./...、Linux amd64/arm64 Agent 交叉编译、web 下 npm run build 均通过（大包警告）。Linux 抓包、浏览器和高流量开销待验证。

- 2026-12-21 · bec0830 · C03/P01/NET01。离开 ESTABLISHED 可确认曾建立，缺少进入时间时不计算握手耗时。开启预览后，已观察到主动发起、目的端口 80 且缺少 Host 的摘要延后 250 ms 补查，最多排队 1024 条。满时直接发送，关闭时排空。只匹配连接生命周期内的请求。更晚到达的证据仍可能遗漏。
- 本轮 Windows 通过 go test -count=1 ./...、go vet ./...、go build ./... 和 Linux amd64/arm64 Agent 交叉编译。summary_test.go、network_test.go 覆盖退出状态、延迟匹配、队列容量、取消排空与时间边界。实机及竞态测试待执行，NET01 继续待验收。

- 2026-12-21 · 0ddbbc0 · P01/U03。连接摘要新增 `http_method`，连接列表显示首请求方法和 Host，历史记录可单独显示 Host。测试见 internal/collector/http_host_test.go。仅覆盖启用预览的 IPv4 明文 80 端口首请求，摘要发出后到达的事件不会回填。
- 同日 Windows 工作区通过 `go test -count=1 ./...`、`go vet ./...`、`go build ./...`、web 目录 `npm run build`（有大包警告）。设置 GOOS=linux、CGO_ENABLED=0，分别以 GOARCH=amd64 和 arm64 构建 ./cmd/agent 通过。未运行 Linux 探针、浏览器交互、双库集成、竞态或升级演练。

每次交付同步更新对应行、状态计数和下一步，追加日期、提交、命令及结果。实机验收另记发行版、完整内核、架构、预期与实际结果、脱敏日志位置。失败项保留复现步骤和修复提交，复测通过后再改状态。

- 5e13ece · P01/P04。JSON 详情改为可折叠结构树，HTTP 请求详情支持复制 request_id，前端构建通过。

- 0cc85c0、2f996aa、ffe9a64、52c0229、db92375 · P01/P04。复制兼容修复、浏览器剪贴板扩展、HTTP 分析自动刷新、筛选栏单行布局和请求 ID 列均已提交并通过前端构建。中断期间没有未提交改动，工作区保持干净。浏览器实机交互、扩展安装和 Linux 抓包仍待验收。
- 2026-12-28 · F03（基于 0e13cb1）。Go 1.26.5、Node 22.14.0。npm run build、go build ./cmd/server、go test ./internal/server -run TestDevelopmentLifecycle 通过，真实 SQLite 服务探活、就绪、取消退出正常。沿用 Vite，本机无 Docker。
- 2026-12-28 · F04（基于 256fe20）。Buf 重复生成哈希一致，go test ./...、go vet ./...、go build ./... 通过。线上保留 HTTP JSON，收发两端共用生成的批次确认类型。
- 2026-12-28 · F05（基于 c8186a5）。npm test 4/4、npm run typecheck 通过。Linux go test -c ./internal/collector 通过。独立工作流仅 main 手动触发，要求实际观测同一子进程执行与退出，尚未运行远程作业。
- 2026-12-28 · C01（基于 b876c88）。go test ./...、go vet ./...、go build ./...、Linux amd64/arm64 Agent 构建通过。覆盖权限、缺失能力、加载失败、模块停止和服务端离线判定，未做 Linux 实机运行。
- 2026-12-28 · C02（基于 deba3c4）。go test ./...、go vet ./...、go build ./...、Linux amd64/arm64 Agent 及采集测试编译通过。覆盖父进程消失、PID 重用、进程组最后线程退出与未知状态。特权作业增加父子身份和执行退出键一致性断言，未做目标内核实测。
- 2026-12-28 · C02 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。8ef8ce8 的 TestPrivilegedProcessLifecycle 首测 /bin/true 的执行身份为空，诊断为 task_struct 同名 BTF 类型冲突。修复后按所需字段校验各定义偏移，冲突时降级。14:39:56 复测执行和进程退出身份相同、父进程键匹配，丢样 0。TestDuplicateTaskLayouts 验证同名一致和冲突两种情况。脱敏记录见本条，原始日志在本地 bin/linux-check-second.log。
- 2026-12-28 · C03 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。TestPrivilegedTCPLifecycle 通过。回环 curl GET、POST 各返回 204，发起 PID 和接收 PID 匹配。原 FD 关闭后副本可通信，拒连未伪造已建立，40 条事件，丢样及摘要淘汰均为 0。乱序建立和旧发起者覆盖由单测验证。脱敏结果见本条，原始日志在本地 bin/linux-c02-c03.log。未验证 HTTPS、跨主机或 HTTP Host 补查。
- 2026-12-28 · C04 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。IPv4、IPv6 回环各发送 3 个 UDP 数据报，空闲 10 秒后各聚合 3 个、载荷 9 字节，命名空间标识正确。跨命名空间隔离和双方进程候选由单测验证，未跨容器实测。原始日志在本地 bin/linux-c04.log。Go 全量测试、vet、构建、前端 5 项测试及构建通过。
- 2026-12-28 · C05 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。共享 FD 发送 1 字节，关闭摘要 sent=1、重传段数 0。非零重传解码、网卡计数回退和回环去重由单测验证，未主动制造丢包。日志 bin/linux-c05.log。Go 全量测试、vet、构建及前端构建通过。
- 2026-12-28 · C06（基于 9060b5f）。Go 全量测试、vet、构建及 Linux amd64/arm64 Agent 构建通过。覆盖 DNS TCP 拆包、连续消息、重传、缺段、超时、HTTP 端口限制、共享地址及跨协议隔离。真实 TCP 53 抓包未验证。
- 2026-12-28 · D01 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。测试子进程有一个已发送未确认事件和一个半写临时文件时 SIGKILL。重开队列仅恢复完整事件，重传内容逐字节一致，确认后队列为空。TestDurableRetry、TestQueueCrashRecovery、TestPriorityReserveAndReplay 通过，另复跑 C02–C06 采集与 DNS 测试。日志 bin/linux-d01.log。go test ./...、go vet ./...、go build ./...、Linux amd64/arm64 构建通过。未执行硬断电，计数不变。
- 2026-12-28 · D02（基于 824b62c）。独立 HTTPS 测试覆盖缺少证书、正确绑定、跨主机拒绝、撤销、更新客户端证书及损坏清单拒绝。go test ./...、go vet ./...、go build ./... 和 Linux 双架构 Agent 构建通过。未切换现场服务。
- 2026-12-28 · D03（基于 9a24986）。同一采样区间跨时区重建事件 ID 一致，SQLite 重开平台后重复写入查询仍为一条、77 字节。双库测试缺少独立实例，跳过。go test ./...、go vet ./...、go build ./...、bash -n deploy/test-replay.sh、Linux amd64 服务端测试编译通过。
- 2026-12-29 · D03/D04（基于 88b3dfa）。未启动容器。SQLite 角色测试验证分析员导出、只读拒绝、管理操作隔离、审计不可写时拒绝下载。go test ./...、go vet ./...、go build ./...、web 下 npm test 和 npm run build 通过。未做 PostgreSQL 迁移及浏览器实测。
- 2026-12-29 · D05 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。独立进程上 v0 关闭、v1 开启（8 连接、头部 1024 字节、超时 2 秒）、v2（16、4096、4 秒）、v3 关闭。相同长头在 v1 超限，v2 成功解析。连接数和超时验证生效配置值，未做饱和压测。日志 bin/linux-d05.log。正负时差和旧版心跳由 SQLite 测试覆盖。Go 全量测试、vet、构建、Linux 双架构编译、前端测试及构建通过。
- 2026-12-29 · U01（基于 202a3ee）。npm test 8 项和 npm run build 通过。python deploy/test-console.py bin/console-check.exe 在临时 SQLite + Chromium 实测管理员、分析员和只读登录、刷新恢复关键词、时区、管理入口、越权链接和 JSON 下载。筛选链接仅保存白名单字段，游标重置。
- 2026-12-29 · U02（基于 b744147）。主机详情展示模块影响，进程关系按同主机身份键查找，进程到连接沿用时间范围。Chromium 三角色经事件详情进入子进程，核对父 PID、连接链接及起止时间。Go 全量测试、vet、构建、前端测试及构建通过。仅在临时 SQLite 库验证。
- 2026-12-29 · U03 · Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。GET 35582、POST 35590 均返回 204，lifecycle.test 与方法及源端点匹配关闭摘要，发起和接收 PID 匹配。summary_discarded=0，summary_open=1，未确认未关闭项归属。日志 bin/linux-u03.log。前端单测、构建和 Chromium 101 条 SQLite 测试数据前后翻页、按同主机域名下钻通过。未覆盖 HTTPS 或原业务部署。
- 2026-12-29 · U04（基于 457c485）。Go httputil 反向代理验证 SSE 首帧、重新连接同步、会话撤销后停止和再次访问 401。Chromium 只读账号在主机页收到心跳后自动更新。go test ./...、go vet ./...、go build ./...、npm test 和 npm run build 通过。未在现场 Nginx 上运行，未改变线上代理。
- 2026-12-29 · R01（基于 ff6397c）。go test ./...、go vet ./...、go build ./...、前端 npm test 和 npm run build 通过。双架构 Linux Agent 与升级器交叉构建通过。临时密钥实测 amd64、arm64 制品签名与离线镜像导入，签名保持一致，镜像与原文件逐字节一致。覆盖新旧密钥交叠和撤销、内核限制篡改、主机缺少内核拒绝、错误架构及仓库冲突。不涉及现场密钥和服务，未执行实际安装。
- 2026-12-29 · R02（基于 1ef15b4）· Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64。deploy/test-linux.ps1 退出码 0。独立临时目录验证签名下载、原子切换、本地失败及模拟控制端不可达时回滚、残留事务恢复、实际 /proc 文件匹配、队列自检与采集探针回归。日志 bin/linux-r02.log。systemd 和远程确认使用测试替身，服务端另用 SQLite 验证权限、心跳过期、模块降级及版本不符。go test ./...、go vet ./...、go build ./...、Linux amd64/arm64 Agent 及升级器构建通过。未切换现场服务，UP03 仍待验收。
- 2026-12-29 · R03（基于 398efb5）。SQLite 旧表迁移、8 方并发领取、重开数据库、离线和过期拦截、审计失败回滚、重复上报及健康确认通过。Ubuntu 20.04.6 LTS / 5.4.0-216-generic / x86_64 隔离测试 TestManagerRollbackAndRecovery/expired 确认未重启服务且未安装目标版本，模拟服务和控制端，日志 bin/linux-r03.log。Go 全量测试、vet、构建、Linux amd64/arm64 升级器编译、前端测试及构建、临时 SQLite Chromium 三角色回归通过。未进行 PostgreSQL 实库迁移、线上任务下发或真实 systemd 切换。
