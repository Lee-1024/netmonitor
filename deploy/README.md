# Linux 部署与验收

## 独立部署

**管理端**。将 [YAML 示例](server.example.yaml) 复制为 `secrets/server.yaml`，设置权限 0600，填写数据库连接和每台主机的令牌。首次启动时，`auth.bootstrap_password` 须为 12 至 256 字节。使用 `admin` 和该密码登录，初始化成功后可移除此项。

```bash
go build -o bin/server ./cmd/server
./bin/server --config secrets/server.yaml
```

**前端**。在构建机运行 `cd web && npm ci && npm run build`，把 `web/dist/` 部署到 Nginx 的站点目录。通过同一站点代理 `/api/` 和 `/artifacts/`，保留请求路径，以便浏览器会话和 Agent 使用该入口。

```nginx
location / { try_files $uri $uri/ /index.html; }
location = /api/v1/live {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    gzip off;
    proxy_read_timeout 60s;
}
location /api/ { proxy_pass http://127.0.0.1:8080; }
location /artifacts/ { proxy_pass http://127.0.0.1:8080; }
```

如果 Nginx 和管理端分机部署，将上游替换为管理端私网地址，并在 YAML 的 `listen` 中绑定对应私网接口。浏览器通过 HTTPS 使用 `secure_cookie: true`。

**Agent**。将目标架构的 Linux 二进制和该主机的令牌部署到受监控主机，以具备 eBPF 权限的账号启动。

```bash
sudo ./agent --run --server https://monitor.example.internal --host-id linux-01 \
  --token-file /etc/netmonitor/agent.token --spool-dir /var/lib/netmonitor/spool
```

`deploy/start.sh` 用于同机开发测试。生产服务各自按上述方式启动。

#### 同机测试开启 HTTP 首请求预览

脚本直接编译并启动管理端和 Agent，子进程继承脚本环境变量。无需创建 systemd 使用的 `/etc/netmonitor/agent.env`，也无需修改服务端 YAML。

按 Ctrl+C 停止旧脚本，在仓库根目录执行下列命令。如果原命令在脚本名后带有主机地址，请保留该参数。

```bash
sudo bash deploy/start.sh
```

首次运行无需准备策略文件。脚本在仓库根目录启动 Agent，自动生成 `data/agent.json`（权限 0600）。systemd 使用新版服务单元指定的 `/var/lib/netmonitor/agent.json`。已有安装需更新服务单元。默认版本 0、HTTP 关闭、解析端口不限、请求和响应各 1024 条、头部 8192 字节、超时 10 秒。

打开「管理 → Agent 配置」，选择已上报心跳的主机，开启 HTTP 明文解析，保存并下发。Agent 启动时及每 30 秒通过令牌读取自身配置，校验并原子写入文件，切换抓包过滤器并清空在途 HTTP 解析状态。约两个心跳周期后刷新数据，核对服务端版本和在线主机的心跳版本。版本冲突时先重新加载。变更的操作者、时间、主机及配置写入 audit 表。

服务端无配置、拉取失败、下发无效或版本更旧时沿用本地配置。同版本内容不同时以服务端为准。配置文件损坏或不可读时启动报错，旧版全零占位配置会自动恢复默认值。配置目录须可写，不要与上传队列目录混用。

等待 Agent 启动后，在同机另一个终端执行 `curl -4 --http1.1 --noproxy '*' http://example.com/`。在「事件列表」选择「HTTP 首请求」，检索 `example.com`，预期看到 GET 和 Host。默认识别所有端口的明文 HTTP/1.x。排除与明文管理端 Host 和端口一致的请求。

解析端口示例为 `80,8080,3000`。端口为 1–65535，逗号分隔，留空表示全部。1–128 个端口时内核只放行源或目的端口命中的 TCP 包及所有 UDP 包。更长名单由用户态过滤。主机 JSON 的 http_syn_seen 和 http_tracked_payload_packets 分别记录命中端口的初始 SYN 数和跟踪到的请求方向数据包数。心跳字段 http_request_header_limit_hits 和 http_response_header_limit_hits 分别累计请求、响应头缓冲区用满仍未找到完整头部的次数。响应方向包含 1xx 临时响应占用的空间。提前断开或缺段不计入超限。udp_capture_socket_drops 为共享套接字累计丢包，包含 HTTP 预览流量。

同时设置 `NETMONITOR_POSTGRES_DSN` 和 `NETMONITOR_CLICKHOUSE_DSN` 后，通过原启动脚本启动双库模式。DSN 示例为 `postgres://user:password@pg:5432/netmonitor?sslmode=require` 和 `clickhouse://user:password@ch:9000/netmonitor`。请通过私有环境配置注入真实密码。数据库需预先创建，账号需有建表及对应读写权限。

ClickHouse 事件按 UTC 接收日期分区。示例按接收时间保留 30 天，到期后退出查询范围，由 TTL 后台合并删除。已经建表的部署修改保留期时，需要同步更新现有表的 TTL。PostgreSQL 保留事件标识和投递状态供重试去重。原 SQLite 数据需另行迁移。

连接池上限按管理端实例计算。示例中每实例最多使用 25 个 PostgreSQL 连接和 10 个 ClickHouse 连接。多实例部署时应按实例数计算总预算，并给数据库的其他客户端留出连接。ClickHouse 当前按上报请求批量写入，数据库确认后才向 Agent 确认。

在仓库根目录构建 `go build -o bin/agent ./cmd/agent` 与 `go build -o bin/updater ./cmd/updater`。在 Linux root 环境执行 `bash deploy/install-agent.sh "$PWD/bin"`。安装器只支持首次安装，保留 bootstrap 回滚目标，不覆盖已有安装。

管理员预先安全分发 `/etc/netmonitor/agent.token`（仅本机令牌，0600）和 `/etc/netmonitor/release-public.pem`（PKIX PEM Ed25519 公钥），创建 root 所有的 0600 `/etc/netmonitor/agent.env`：

```ini
SERVER_URL=https://monitor.example.internal
HOST_ID=registered-host-id
# 可选：私有 CA，文件应由 root 管理
SSL_CERT_FILE=/etc/netmonitor/ca.pem
```

配置完成后执行 `systemctl enable --now netmonitor-agent netmonitor-updater`。Agent 以 root 运行以采集 eBPF；更新器以 root 切换版本并重启 Agent。不要赋予普通用户修改安装目录、unit、环境文件或公钥的权限。更新器仍须对制品进行独立验签，导入清单不表示升级已成功。

`bash deploy/acceptance.sh` 执行 Go 测试、构建与本地授权/幂等接口验收。`PROBE_EBPF=1 BUILD_WEB=1 bash deploy/acceptance.sh` 额外实际探测 eBPF 并构建前端。eBPF 探测须在适配 Linux 内核和权限下运行；脚本不会执行真实升级。`ACCEPTANCE_PORT` 可指定固定回环端口，默认由系统分配。临时目录保留测试凭据、数据库与日志供核验，请验收后按本机安全流程清理。

### 对照 HTTP 首响应

按上文开启 HTTP 预览。向可访问的 IPv4 或无扩展头 IPv6 明文 HTTP/1.x 服务发起请求，例如以下命令。

```bash
curl -4 --http1.1 --noproxy '*' -sS -o /dev/null -w 'HTTP %{http_code}\n' http://example.com/
```

在「事件列表」选择「HTTP 首响应」，按 Host 搜索并对照状态码。打开 JSON，复制 request_id，切换到「全部类型」搜索该值，可核对同一次请求和响应。两条记录的端点均按客户端到服务器排列。耗时从请求头收齐到最终响应头收齐，包含可能的请求体上传时间，不含响应正文下载。100 等临时响应会跳过，101 作为协议切换结果。

启用时会增加TCP 双向报文采集量。请求和响应各最多跟踪 1024 条，每阶段最多 8 KiB 和 10 秒。支持串行复用，按 Content-Length 或 chunked 分帧跳过正文。分块长度行及尾字段区各限 8 KiB。格式异常或一包内包含多条完整请求时停止后续跟踪。流水线请求不保证配对。缺段、超限、超时或未观测到响应时可能只有请求事件，不能据此判定请求失败。

### 只有 DNS 事件时如何排查

启动日志中检查 http_preview_active。打开主机资产清单，记录同一主机的 HTTP 预览、首请求数和首响应数。测试后等待一个心跳周期（约 30 秒）再刷新。两项计数在 Agent 重启后清零，统计入队前的解析结果，会包含其他进程的流量。

- 两项都不增加时，检查预览开关、端口白名单、抓包队列丢包及是否抓到 SYN。
- 只有请求增加时，检查回包是否走同一接口、是否缺段、响应头是否超过 8 KiB 或超过 10 秒。
- 两项增加但事件为空时，先清空筛选，再检查待上传事件数和队列丢弃数。
- 对照 curl 的 `-w 'HTTP %{http_code} %{local_ip}:%{local_port} -> %{remote_ip}:%{remote_port}\n'`。连接摘要只在 TCP 关闭后生成，先取消域名过滤按进程 curl 查找对应端点。

### 受管采集状态

主机详情的 capabilities.ebpf 是启动时的基础能力检查。capabilities.modules 单独记录 tcp_state、tcp_accept、tcp_bytes 和 packet 的实际状态、挂载目标、原因及影响。active 表示挂载或初始化完成，不能据此推断无丢包。blocked 表示依赖模块未就绪。permission_denied、unsupported、failed 分别表示权限不足、缺少支持和其他运行错误。

受管采集异常退出会在释放资源后尝试上报 stopped，最多等待 3 秒。送达后主机立即显示离线。网络不可用时仍按末次心跳时间判定。

### 进程生命周期

Linux 受管 Agent 先尝试挂载执行和退出探针，再遍历 /proc 生成 process_snapshot。两路记录可能交错，按 process_key 关联，沿 parent_key 查找父进程。parent_pid 单独出现时不能据此拼接历史进程。快照仅包含遍历时仍可读取的进程。

exec 表示执行程序。内核报告线程组已无存活线程时记录 process_exit，其余退出记录为 thread_exit。内核字段不足时身份可能缺失，不能将缺失推断为进程仍在运行。探针不可用时仍尝试发送启动快照。通过 Linux privileged collector 作业验证 /bin/true 的执行、退出及父进程身份。

UDP 流按当前网络命名空间、接口、方向及源和目的端点分组。回环只保留接收副本，direction 为 loopback，sender_candidates 和 owner_candidates 分别表示发送及接收候选。unknown 方向省略 outgoing。命名空间缺失或不一致时不关联进程。未进入其他网络命名空间采集。

interface_traffic 记录两次心跳采样间的网卡字节和包数差值，包含未建立连接的网络流量，不推断进程。首样本和计数回退时不生成对应网卡差值。lo 只计接收副本，不跨虚拟网卡累加。TCP 关闭摘要的 tcp_bytes 为内核 TCP 数据计数，retransmitted_segments 为累计重传段数，缺失表示不可用。UDP payload_bytes 仅包含载荷。这些口径不能相加。

明文 DNS 同时观察 UDP 和 TCP 53。TCP 需看到握手，最多保留 256 个方向流，空闲 30 秒清理，缺段时放弃当前方向。主机 dns_query_timeouts 统计未在 10 秒内观测到匹配响应的 A/AAAA 查询，可能包含抓包遗漏。域名候选的 transport 标明协议，source 区分匹配查询与本地 stub，confidence 区分客户端地址、仅主机级别或共享地址。候选不能证明应用实际访问了该域名。

队列为 connection_summary、exec 和 process_exit 预留容量上限的 10%。优先事件可用全部剩余空间，普通事件在总占用达到 90% 时停止接纳。每次扫描先上传优先事件，不驱逐已落盘记录。queue_priority_drops 与 queue_regular_drops 分别表示本次运行因容量拒绝的两类事件数。Linux 重启时先取得队列锁，再清理未完成重命名的临时文件，完整事件保留至服务端确认。

### Agent 双向 TLS

默认保持既有令牌模式。启用时让 Agent 和 Updater 直接连接 Go HTTPS 监听器。服务端同时指定 `--tls-cert`、`--tls-key`、`--agent-client-ca` 和 `--agent-cert-pins`。客户端 CA 使用 PEM 格式。指纹清单为 JSON 对象，键为令牌绑定的主机 ID，值为允许的客户端叶证书 SHA-256 指纹数组。使用 64 个十六进制字符，不带冒号。同一指纹仅允许绑定一台主机。

```sh
openssl x509 -in client.pem -outform DER | openssl dgst -sha256
```

Agent 和 Updater 均添加 `--client-cert client.pem --client-key client.key`，保留原主机令牌，服务端证书仍须受客户端信任。证书需支持客户端认证。配置开启后，只有 Agent API 需要客户端证书，管理页面仍沿用原登录方式。终止 TLS 的代理不能代替原客户端连接。

轮换时先原子替换指纹清单，允许新旧两个指纹，再更新客户端证书和私钥。确认新连接正常后移除旧指纹。服务端每次 Agent 请求重读清单，清单读取或解析失败会拒绝请求。撤销时移除对应指纹，保留其他主机条目。客户端每次新建控制连接加载密钥对，增加握手开销。更换客户端 CA 需重启服务端。

### 账号与事件导出

升级时原有账号保留管理员权限。新建账号默认只读，可查询主机、事件、趋势与版本任务列表。分析员还可下载本页事件，管理员可维护账号、主机配置和升级任务。管理员令牌模式保留管理权限。事件查询默认最近 24 小时，最长 31 天。使用 export=json 导出时沿用当前筛选和游标重新查询，最多 500 条，实时新增数据可能改变结果。audit 表的 events_export 记录操作者、目标主机、类型、时间范围、游标和条数，不保存关键词或事件正文。审计失败时不返回文件。

主机 clock_offset_ms 使用 Agent 心跳 sent_at 减去服务端接收时间，正值表示发送时间领先。单向网络延迟会降低估算值，不能作为精确校时依据。旧版 Agent 不显示时差，在线状态仍按服务端接收时间判断。

实时状态端点 GET /api/v1/live 直连 Go，代理配置见 deploy/proxy/live.conf。总览、主机和网卡页首次连接及重连时重新查询当前状态。服务端每 5 秒检查会话和主机变更，空闲时最多 30 秒通知一次刷新。断线重试间隔从 1 秒增长到最多 30 秒，收到 401 或 403 后停止重试。流只传刷新信号，历史事件仍通过事件检索查询。

### 离线发布和公钥轮换

签名机使用独立 Ed25519 私钥。下例声明仅允许 Linux amd64 上的 5.4.0-216-generic。多个完整内核版本用逗号分隔，最多 64 项。只填写经过验证的组合。版本名在管理端全局唯一，不同架构需使用不同版本名。

```sh
go run ./cmd/release --binary ./agent --private-key-file /secure/release-private.pem \
  --version v1-amd64 --arch amd64 --kernels 5.4.0-216-generic \
  --url https://release.example/artifacts/agent > release.json
```

将二进制和清单带到内网，可信公钥通过独立渠道预置。以下操作无需私钥或访问原下载地址。离线机可提前编译 cmd/release 后直接运行。

```sh
go run ./cmd/release --import-manifest release.json --binary ./agent \
  --public-key-file /etc/netmonitor/release-public.pem \
  --repository ./artifacts --url https://monitor.example/artifacts > mirror.json
```

目录须支持硬链接，并由 Go 的 --artifact-dir 或内网 HTTPS 静态服务提供。命令校验签名、摘要和 ELF 架构，按 agent-摘要 发布文件，再输出可在版本升级页导入的 mirror.json。已有同名文件仅在内容一致时复用。下载 URL 可随镜像位置变化，签名覆盖版本、系统、架构、摘要以及非空内核列表。管理页面导入仅检查格式，升级器独立验签。已声明内核时，控制端要求最新心跳匹配，升级器还会检查本机内核。

先更新管理端和升级器，再使用带内核声明的清单。旧版升级器无法验证新版签名。省略 --kernels 保留旧签名格式，只限制操作系统和架构。兼容声明不能替代实际安装验收。

轮换时将新旧 PKIX PUBLIC KEY PEM 块合并到同一个临时文件，在原目录原子替换 --public-key-file 指向的文件。确认新签名可用后再次原子替换，仅留新公钥。文件及其目录只允许受信管理员写入。升级器启动、下载前及下载校验后读取该文件，清单不受信或公钥文件损坏时拒绝安装。撤销不会自动回滚已安装版本。

### 升级健康确认

先部署支持健康查询的控制端，再更新升级器。新 Agent 必须带有队列自检及 systemd 实例标识，构建版本须与发布清单 version 完全一致。旧升级器不会执行新增的远程检查。旧 Agent 可作为本地回滚目标。

切换后，升级器执行版本命令并连续检查服务状态，读取 systemd MainPID 和 InvocationID，核对 /proc 下实际执行的文件与目标制品。随后每 3 秒向 GET /api/v1/agent/upgrades/{id}/health 查询本机任务，最多等待 90 秒。代理须允许携带 Agent 身份的该请求。

控制端只对 verifying 阶段的同主机任务返回健康信息。最近 45 秒内收到的在线心跳必须匹配发布版本，tcp_state、tcp_accept、process、packet 和 tcp_bytes 均须 active。受管 Agent 每次心跳前在队列目录写入临时标记、同步、读回、删除并同步目录，结果为 capabilities.queue_self_check。该检查不上传测试事件，也不证明历史积压已排空。

升级器将远程心跳的 invocation_id 与本机实例比对，成功前再次核对运行实例和文件。超时、实例变化或未通过检查时恢复旧版本，控制端不可达也能执行本地恢复。查看升级器日志定位失败原因。缺少 BTF 导致模块降级的主机会被拒绝升级，应先核对目标主机能力。

### 升级任务控制协议

先让旧任务结束并确认终态，备份管理库，再部署新版控制端和升级器。控制端启动时为已有 upgrades 表增加 not_before、expires_at、claim_id 三列。旧 GET 轮询只返回历史未绑定任务。新版升级器通过 POST /api/v1/agent/upgrades/claim 主动领取，新任务不会发给旧升级器。不要让两个版本的升级器同时管理同一台主机。

单机创建接口接受 RFC3339 格式的 not_before、expires_at。页面按浏览器本地时间输入。未指定时使用服务端当前时间作为起点，截止时间默认为起点后 24 小时。窗口含开始、不含结束。控制端在创建、领取、状态上报和列表读取时清理已到期的待处理任务，不依赖定时器。心跳超过 90 秒或明确停止时不能领取或开始切换。主机离线本身不代表任务失败。

领取标识保存在安装目录 claim-id 文件，沿用原主机令牌和可选 mTLS 身份校验。重启须保留该文件，不能从其他安装目录复制。领取或下载阶段同一标识重试可取回原任务，其他标识无法领取。已开始切换的任务不再派发，由本地事务日志恢复。过期时不强制中止正在进行的切换、验证或回滚。

状态版本是固定阶段序号。新任务上报须携带 claim_id 和匹配的 state_version。

| 序号 | 状态 | 含义 |
|---|---|---|
| 0 | pending | 等待窗口和主机上线 |
| 1 | claimed | 已绑定领取实例 |
| 2 | downloading | 正在下载 |
| 3 | switching | 控制端已核准切换 |
| 4 | verifying | 验证运行状态 |
| 5 | confirmed | 控制端已用 invocation_id 重新核对目标版本健康心跳 |
| 6 | rolling_back | 正在恢复旧版本 |
| 7 | succeeded / failed / rolled_back / expired | 终态不可覆盖 |

确认后才接受成功。重复上报相同状态不改时间和消息，不重复记账。状态回退、抢占或版本错误返回 409。已过期任务接收迟到的失败或回滚通知后仍保留 expired，允许本地待发箱清理。创建及状态变化在同一数据库事务写入 audit，按 upgrade_create 和 upgrade_status 检索。记录包含任务、主机、操作者、窗口、前后状态和阶段序号。
