# Netmonitor

面向 Linux 的进程级网络监控系统，后端使用 Go，规划前端为 Next.js + React + TypeScript。

当前已实现进程身份键、事件信封校验和结构化日志基础；尚未实现实际网络采集和服务入口。

## 开发验证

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

设计与进度参见 [开发入口](docs/development/README.md)。
