# 身份与事件契约 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 建立可测试的 Go 身份与事件契约，为真实采集和可靠传输提供共同基础。

**Architecture:** 单 Go 模块，identity 负责稳定进程键，contract 负责事件信封。此批不创建模拟采集服务，不声称完成 Linux 监控；执行完成后将 roadmap 的 F03–F05 展开为下一份工程计划。

**Tech Stack:** Go 标准库；模块路径暂用 netmonitor，仅用于本地仓库。

---

工作目录为仓库根。执行前读取工程约束，确认 Go 已安装；实际 Go 版本记录到运行手册，go mod init 自动写入所用工具链对应的 go 指令。若尚未初始化 Git，先创建本地仓库，提交仅包含本任务文件。

## Task 1：进程身份（F01）

文件：创建 go.mod、internal/identity/process.go、internal/identity/process_test.go。

- [ ] 执行 `go version`、`git status --short`；若不是 Git 仓库，执行 `git init`。执行 `go mod init netmonitor`，预期生成 go.mod。
- [ ] 创建以下测试：

```go
package identity

import "testing"

func TestProcessIdentitySeparatesReuse(t *testing.T) {
    a := Process{HostID: "h", BootID: "b", PID: 42, StartTicks: 100}
    b := a
    b.StartTicks++
    if a.Key() == b.Key() { t.Fatal("PID reuse must create a new key") }
    b = a
    b.BootID = "new-boot"
    if a.Key() == b.Key() { t.Fatal("boot must scope process identity") }
    if a.Key() != a.Key() { t.Fatal("key must be stable") }
}
```

- [ ] 运行 `go test ./internal/identity -v`，预期因 Process 未定义失败。
- [ ] 创建实现：

```go
package identity

import (
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
)

// StartTicks is the process start time in kernel clock ticks since boot.
type Process struct {
    HostID string
    BootID string
    PID uint32
    StartTicks uint64
}

func (p Process) Key() string {
    data, _ := json.Marshal(p) // All fields have infallible JSON encodings.
    sum := sha256.Sum256(data)
    return hex.EncodeToString(sum[:])
}
```

- [ ] 执行 `gofmt -w internal/identity` 和 `go test ./internal/identity -v`，预期 PASS。
- [ ] 执行 `git add go.mod internal/identity`、`git commit -m "feat: define stable process identity"`。

## Task 2：事件信封（F02）

文件：创建 internal/contract/event.go、internal/contract/event_test.go。序号从 1 开始；新 Agent 实例使用新实例 ID，重试保留原事件 ID/序号。接收时间由服务器写入，不由 Agent 伪造。

- [ ] 创建测试：

```go
package contract

import (
    "testing"
    "time"
)

func TestEnvelopeValidation(t *testing.T) {
    good := Envelope{SchemaVersion: 1, EventID: "e", HostID: "h", BootID: "b", AgentInstanceID: "a", Sequence: 1, ObservedAt: time.Unix(1, 0)}
    if err := good.Validate(); err != nil { t.Fatal(err) }
    cases := []Envelope{good, good, good, good, good, good, good, good}
    cases[0].SchemaVersion = 2
    cases[1].EventID = ""
    cases[2].HostID = ""
    cases[3].BootID = ""
    cases[4].AgentInstanceID = ""
    cases[5].Sequence = 0
    cases[6].ObservedAt = time.Time{}
    cases[7].EventID = " "
    for i, v := range cases {
        if v.Validate() == nil { t.Errorf("case %d accepted invalid envelope", i) }
    }
}
```

- [ ] 运行 `go test ./internal/contract -v`，预期因 Envelope 未定义失败。
- [ ] 创建实现：

```go
package contract

import (
    "errors"
    "strings"
    "time"
)

type Envelope struct {
    SchemaVersion uint32 `json:"schema_version"`
    EventID string `json:"event_id"`
    HostID string `json:"host_id"`
    BootID string `json:"boot_id"`
    AgentInstanceID string `json:"agent_instance_id"`
    Sequence uint64 `json:"sequence"`
    ObservedAt time.Time `json:"observed_at"`
    ReceivedAt time.Time `json:"received_at"`
}

func (e Envelope) Validate() error {
    if e.SchemaVersion != 1 { return errors.New("unsupported schema version") }
    for _, s := range []string{e.EventID, e.HostID, e.BootID, e.AgentInstanceID} {
        if strings.TrimSpace(s) == "" { return errors.New("missing event identity") }
    }
    if e.Sequence == 0 { return errors.New("sequence must start at one") }
    if e.ObservedAt.IsZero() { return errors.New("missing observation time") }
    return nil
}
```

- [ ] 执行 `gofmt -w internal/contract`、`go test ./...`、`go vet ./...`，预期测试通过且 vet 无诊断。此校验不替代后续服务端身份认证。
- [ ] 执行 `git add internal/contract`、`git commit -m "feat: define validated event envelope"`。

## 批次交付

- [ ] 更新开发台账，仅将 F01/F02 标记完成，附实际测试命令及结果。
- [ ] 检查 `git diff --check` 和 `git status --short`，保留无关用户修改。
- [ ] 按 F03–F05 准备下一批文件级计划，核实 Go、Next.js、Node.js 的工具链要求，再创建工程入口与锁文件。

本计划刻意只覆盖已明确的首批契约，不用几段示例代码假装实现完整采集系统。后续按开发路线逐批细化并验收。
