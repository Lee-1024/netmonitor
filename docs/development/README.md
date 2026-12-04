# 开发执行入口

基准日期：2026-12-04。设计依据：[系统设计](../design/network-monitor-design.md)。当前仓库只有文档，无实现、依赖锁文件或已通过的测试。

## 文档与执行顺序

1. [开发路线与任务台账](roadmap.md)：全系统工作范围、依赖和里程碑。
2. [验收与兼容测试](acceptance.md)：每次交付必须提供的证据。
3. [首批可执行计划](../superpowers/plans/2026-12-04-foundation.md)：从事件契约与工程起点开始。

按任务依赖顺序执行。任务状态依次为未开始、进行中、待验证、完成、受阻；完成必须附带测试命令、结果和关联提交。文档中的复选框全部表示尚未完成的工作，不代表已有功能。

每个子系统开始前，将台账中的工作包展开成独立的文件级实施计划，并复核接口与验收用例。全系统路线不冒充完整代码实施计划；首批先固定身份和数据契约，避免 Agent、服务端与页面各自定义冲突字段。

## 工程布局

```text
cmd/agent/                 Linux 采集进程入口
cmd/server/                中央 API 与接入入口
cmd/updater/               独立更新器入口
internal/identity/         主机及进程身份
internal/contract/         内部事件信封与校验
internal/agent/            调度、聚合和健康报告
internal/collector/        能力探测与可替换后端
bpf/                       eBPF 源码及生成规则
internal/transport/        批量传输、确认、重试
internal/spool/            有界持久化队列
internal/server/           接入、查询、权限与规则
internal/storage/          PostgreSQL/ClickHouse 适配
internal/updater/          签名、任务状态与本地恢复
api/proto/                 Agent 控制和事件传输协议
api/openapi/               管理 API 契约
web/                       Next.js + TypeScript
deploy/                    开发编排、代理、服务与安装包
tests/integration/         数据库与跨模块集成测试
tests/e2e/                 端到端场景
tests/compat/              真实内核测试清单和结果
docs/runbooks/             安装、故障、恢复与升级手册
```

这是拟创建布局，当前不声称上述代码文件已存在。Go 采用单模块，三入口共享契约但不交叉依赖各自主流程。前端独立 package.json 与锁文件。

## 开发约束

- Windows 可编辑、执行纯 Go 单元测试及前端检查；eBPF 编译、加载和内核行为验证在 Linux VM/真实主机完成。
- 不使用 mock 成功代替真实探针验证；模拟事件必须标记为测试数据。
- 工具链与依赖在实际创建工程时核实官方兼容要求并锁定版本，不使用浮动 latest。
- 新增行为先写能暴露错误的测试，再实现和验证；纯文档/静态配置不添加镜像式测试。
- 每个小任务独立提交。首次执行先确认 Git 仓库状态；当前未发现 .git，不将提交作为已经完成的事实。
- 未通过前置里程碑，不将页面中的模拟数据接入默认生产流程。
- 不自动部署生产主机、不自动开放防火墙、不自动关闭安全策略。

## 完成标准

功能正确、相关测试通过、诊断与失败路径明确、契约与安装说明同步更新，必要时附 VM 验证证据。采集功能必须报告支持条件和缺口；升级功能必须测试恢复，不以进程启动作为成功的唯一标准。
