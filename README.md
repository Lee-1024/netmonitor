# Netmonitor

面向 Linux 的进程级网络监控系统，后端使用 Go，规划前端为 Next.js + React + TypeScript。

当前已实现进程身份键、事件信封校验、结构化日志及中央 HTTP 服务入口；尚未实现实际网络采集和数据库接入。

## 启动中央服务

```sh
go run ./cmd/server --listen 127.0.0.1:8080 --log-level debug
```

GET /healthz 返回 200，表示进程存活；GET /readyz 当前返回 503，明确表示存储尚未接入。支持 Ctrl+C / SIGTERM 优雅停止。默认仅监听本机；日志以 JSON 输出到 stderr。当前监听服务是开发基础，不应直接暴露到公网。

## 开发验证

### 连接关闭摘要

统一模式 --watch-network 在 TCP close 时额外输出 connection_summary，包含最新两端地址、已观测起止时间、观测持续时间、发起/接收进程证据。观察到主动 syn_sent 和 established 时输出 connect_duration_ns；这不是应用请求耗时。

没有看到建立状态时 outcome=establishment_not_observed，不判定连接失败。缺少主动起点时 partial=true，入站摘要通常也为 partial。只总结已观测事件，不保证完整性；乱序旧事件被忽略，尚未关闭的连接退出时不伪造关闭摘要。缓存上限 65536，perf 报告丢失后清空；退出日志给出丢弃和仍开放的摘要数。过滤在聚合后执行，摘要遵循关闭事件的端口/IP 过滤。socket 指针复用、未报告的丢失仍可能影响聚合，暂不作为永久连接历史。

### 统一模式中的入站接收关联

--watch-network 的 tcp_accept 和 tcp_state 共享会话 HMAC 密钥，输出一致的 socket_token；已收到接收事件后，同一 socket、相同端点且时间不早于接收事件的状态可增加 receiver 与 owner_status=receiver_observed。receiver 表示内核接收执行主体，不是当前唯一 FD 持有者。

不追溯改写已经输出的 established 事件（它通常早于应用 accept）；跨 perf 通道乱序也可能导致部分状态无法关联。缓存最多 65536 条，关闭、重新主动连接、perf 丢失时清理，证据最长有效一小时。指针复用及未观测丢失仍是限制，不是永久连接 ID。单独运行两种模式密钥不同，不跨进程关联。尚未合并 syscall FD，也未建立完整连接历史记录。

### 按服务端口查看两端事件

```sh
sudo ./bin/agent --watch-network --port 8089
sudo ./bin/agent --watch-network --local-port 8089
```

--port 匹配本地或远端任一端口，因此本机 curl 的客户端状态、server 的服务端状态与 tcp_accept 都可显示；--local-port 仅显示服务端视角。与 --remote-ip/--remote-port 同时指定时条件按 AND 组合。支持 IPv4/IPv6，0 表示不限，仅过滤用户态输出。--watch-tcp-states 同样支持这两个参数。初始 local=IP:0 的事件可能不匹配仅本地端口筛选，这是内核尚未分配端口的实际状态。

### 统一 TCP 观测入口

```sh
sudo ./bin/agent --watch-network
sudo ./bin/agent --watch-network --remote-ip 127.0.0.1
```

同时启动 TCP 状态和 TCP 入站接收探针，stdout 按行输出 tcp_state/tcp_accept，中文日志写 stderr。任一模块加载或运行失败都会停止整组并等待探针清理；Ctrl+C 退出两组探针。回调串行化避免 JSON 行交错，不保证不同 CPU/探针的时间顺序。

remote-ip/remote-port 均指观测主机的远端：入站是客户端，出站是目标服务。统一模式不支持 states 或 accept 专属过滤，以免静默隐藏另一类事件。当前只是统一采集生命周期，尚未把两个事件合成完整连接记录；入站 PID 仍在 tcp_accept 中，不会自动出现在 tcp_state 中。BTF 和 inet_csk_accept 挂载条件仍然必需，不会静默降级。

### TCP 入站端点与接收进程（需要内核 BTF，待实机验证）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --watch-tcp-accepts --accept-comm server
```

测试服务运行 `./bin/server --listen 127.0.0.1:8089`，另一个终端执行 `curl http://127.0.0.1:8089/healthz`。预期 tcp_accept 记录包含 server 的 PID、local=127.0.0.1:8089、remote=127.0.0.1:客户端临时端口、status=socket_accepted。

探针挂载 inet_csk_accept 返回点，通过本机 BTF 读取 sock_common 的 IPv4/IPv6 和端口字段，寄存器布局也由 BTF 获取，当前仅适配 amd64/arm64。缺少 BTF、字段或符号时明确报错，不回退到硬编码偏移。支持 --accept-pid/--accept-comm 输出过滤。

事件表示内核返回新 socket，早于 accept syscall 安装 FD；不能代替 syscall 最终成功记录。尚未合并 accepted_fd、socket_token、TCP 状态与网络命名空间；异步接收可能显示执行工作线程。perf lost_samples 不包含 kretprobe missed 或 probe_read 失败，不能作为零丢失承诺。IPv6 scope 尚未采集。

### accept 输出过滤

```sh
sudo ./bin/agent --watch-accepts --accept-comm server
sudo ./bin/agent --watch-accepts --accept-pid 12345
```

默认隐藏 EAGAIN；如需查看，添加 --accept-include-would-block，此类事件状态为 would_block，不计为真实连接失败。其他错误仍输出。进程名按内核短名称精确匹配，PID 和进程名同时指定时需同时满足。可用 `ps -eo pid,comm` 查实际名称；编译为 bin/server 后运行时通常为 server。退出日志显示 shown/filtered 数量，筛选不减少内核采集量。

### 入站接收进程（Linux，待实机验证）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --watch-accepts
```

另开终端启动 `go run ./cmd/server --listen 127.0.0.1:8089`，第三个终端执行 `curl http://127.0.0.1:8089/healthz`。预期看到服务进程的 accept_return，status=accepted、accepted_fd 为新 FD，syscall 区分 accept/accept4。非阻塞服务的 EAGAIN 是正常的无待接收连接状态，不表示已接收连接失败。

当前只捕获返回时接收主体及 FD，不捕获监听 FD、客户端/本地地址或 socket_token，endpoint_status=not_collected，protocol=unknown（Unix socket 也能 accept）。未关联 TCP 状态；端点采集需要后续 socket 级探针，不能异步读取已复用 FD 后当作当时端点。io_uring accept 及其他非 syscall 路径不在当前覆盖范围内。

### 主动 TCP 发起者证据

`--watch-tcp-states` 在 close → syn_sent 时记录 `initiator`（PID/TID/UID/comm/observed_ns），后续相同 socket_token 状态可携带该证据，`owner_status` 为 `initiator_observed`。过滤在关联之后执行，因此只显示 established/close 时仍可携带发起者。

这是 SYN_SENT 时执行主体，不保证当前 socket 的唯一持有进程；内核线程或异步执行场景可能只看到实际执行者。尚无进程启动时间/稳定进程键，不能用历史 PID 查询现在的进程身份。入站仍为 not_correlated。

关联缓存上限 65536 条；超限清空，关闭/重新发起/perf 丢失会清理，关联有效期一小时。未观察到初始状态、事件乱序、未统计的探针输出失败和 socket 地址复用仍可能影响关联，不作为完整审计或阻断依据。Linux 探针变更须实机验证。

### 减少 TCP 输出噪声

```sh
sudo ./bin/agent --watch-tcp-states --remote-ip 153.3.238.127 --remote-port 443
sudo ./bin/agent --watch-tcp-states --remote-port 443 --states established,close
```

筛选仅影响用户态输出，不减少探针采集量；IP、端口、新状态条件同时满足才输出。不接受域名；IPv6 使用不带方括号的 IP。筛选参数用于其他模式时会报错，防止静默失效。

TCP 事件增加 socket_token，通过会话随机密钥对内核 socket 地址做 HMAC，避免暴露指针。本次运行中同一存活 socket 即使本地端口从 0 变为实际端口，token 也保持一致。重启采集后 token 改变；内核指针释放复用后 token 可能重复，因此它是辅助关联证据，不是永久唯一连接 ID，不能仅凭 token 合并所有历史事件。PID 归属仍未实现。

### 实时 TCP 状态（Linux，待实机验证）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --watch-tcp-states
```

在另一终端执行 curl，查看 syn_sent → established 及关闭状态，或访问本机服务观察被动连接状态。事件来源为 sock:inet_sock_set_state，协议明确为 tcp，包含 local、remote、old_state、new_state。端口按 tracepoint 主机字节序解释。

该模式尚未关联 PID、connect 调用、socket 稳定标识或网络命名空间，不能仅凭同一端点认为是同一条连接；owner_status 为 not_correlated。不会把软中断当前 PID 误报成业务进程。未实现 accept 返回值、失败原因归因、历史查询；不根据缺失 established 事件判断连接失败。探针挂载前发生的状态不会补发。动态检查 tracepoint 布局，不兼容或不存在时明确失败；日志报告 perf 丢失，不代表已统计所有内核输出失败。

connect 事件现增加 address_family（AF_INET/AF_INET6/AF_UNIX/AF_UNSPEC）与 error_name（例如 ENETUNREACH、EINPROGRESS）。AF_UNSPEC 标为 disconnect_attempt，仅表示请求解除 socket 关联，不证明 TCP 已关闭。protocol 暂为 unknown，不根据端口推断 TCP/UDP。地址读取支持仅含地址族的短 sockaddr，避免将合法 AF_UNSPEC 错报读取失败。错误名称按 Linux amd64/arm64 ABI 解释，其他架构尚未验收。

### 实时 connect 系统调用追踪（Linux，待实机验证）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --watch-connects
```

另一个终端运行 `curl --max-time 10 https://www.baidu.com -o /dev/null`。可用 `grep --line-buffered '"comm":"curl"'` 过滤 stdout，stderr 保留诊断日志。

输出 connect_enter（PID/TID、FD、目标 IP/端口）和 connect_return（返回值）。-115 显示 in_progress，0 显示 syscall_succeeded，其他错误保留负返回值；异步连接最终是否建立尚未追踪。两个事件分别记录内核时间，可按 PID/TID 对照，尚未合并为稳定连接 ID。跨 CPU perf 事件可能乱序，丢失事件会报告。

探针从 tracefs format 读取参数偏移，只接受已实现的 64 位参数布局；缺失挂载点、权限或不兼容布局直接报错，不猜偏移。使用 probe_read 兼容初始 5.4 基线。connect 也用于 UDP，当前不能认定传输协议，不包含 accept 入站、完整 TCP 生命周期、本地端点、域名或请求正文。IPv6 scope 使用接口索引表示。

### TCP 存量连接快照（Linux）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --tcp-snapshot
```

输出当前网络命名空间的 IPv4/IPv6 TCP 连接与监听端口，包含 local、remote、state、inode、owners（PID/短名称）。通过 /proc 扫描 socket FD，允许共享 socket 对应多个进程。权限不足或进程退出导致无法读取时输出 WARN；空 owners 表示未找到归属。

这是非原子存量快照，不捕获短连接、不推断入站/出站、不保证 PID 在后续查询时仍对应同一进程；容器独立网络命名空间尚未遍历。可启动一个持续连接或监听服务验证，不能用已经结束的 curl 验收该功能。实时 TCP 追踪仍需实现。

### 实验性进程事件采集（Linux）

```sh
go build -o bin/agent ./cmd/agent
sudo ./bin/agent --watch-processes
```

另一个终端执行 `curl https://www.baidu.com` 或 `/bin/true`，观察 stdout 的 exec/thread_exit JSON，Ctrl+C 停止并卸载探针。日志输出到 stderr，丢失记录写 WARN。该实现待 Linux 实机验证；当前只记录 PID/TID、UID、短名称和内核单调时间，不包含网络端点、父进程、启动快照或稳定进程键，不能用于完整生命周期判断。thread_exit 是线程退出，不等同于整个进程结束。

Agent 环境诊断（JSON 结果到 stdout，中文结构化日志到 stderr）：

```sh
go run ./cmd/agent --diagnose
```

Linux 上执行真实 eBPF 类型与 helper 探测：

```sh
sudo go run ./cmd/agent --probe-ebpf
```

该操作临时创建并关闭 BPF 对象，不挂载采集程序。旧内核可能需要调整本进程 memlock 限制，失败原因写入报告。检查 kprobe/tracepoint/socket-filter、hash/perf-event-array/ringbuf 和 kprobe 下的常用 helper。状态区分 supported、unsupported、permission_denied、error；权限/资源错误不能当作内核不支持。探测通过仍不代表实际网络采集已经启用。

当前探测依赖固定为 cilium/ebpf v0.11.0，使用本地已有且已检查 API 的版本作为初始适配；尚未完成 Linux 实测和依赖升级评估，不能据此声明正式兼容范围。

Linux 上检查发行版、内核版本及 BTF 文件可访问性，区分缺失和权限错误。非 Linux 明确报告 unsupported_os。BTF 文件存在不代表 eBPF 探针已经可用；当前采集状态为 not_implemented，不会伪报监控已启用。

```sh
go test ./...
go vet ./...
go build ./...
```

当前本机工具链为 Go 1.26.5。纯 Go 基础测试可在 Windows 运行，eBPF 加载与兼容性必须在 Linux 验证。

## 中文注释与日志规范

- 导出接口和关键关联、恢复、去重逻辑写中文注释，解释约束与原因。
- 使用 internal/logging 的 JSON 日志器，统一 time、level、msg、component 字段。
- 生命周期用 INFO，降级/重试用 WARN，无法继续处理的错误用 ERROR，诊断细节用 DEBUG。
- 按场景补充 host_id、event_id、connection_id、task_id、duration_ms 和 error；错误在处理边界记录一次，不在纯校验函数中重复打印。
- 不记录凭据、原始正文和敏感命令行；日志默认由调用方输出到 stderr，交给服务管理器收集和轮转。
- 高频事件使用计数器或限频汇总，禁止每包 INFO 日志。当前日志工具不自动脱敏，调用方必须筛选字段。

设计与开发台账保留在本地 docs/，不再纳入 Git 跟踪。
