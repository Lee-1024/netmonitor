# Linux 部署与验收

在仓库根目录构建 `go build -o bin/agent ./cmd/agent` 与 `go build -o bin/updater ./cmd/updater`。在 Linux root 环境执行 `bash deploy/install-agent.sh "$PWD/bin"`。安装器只支持首次安装，保留 bootstrap 回滚目标，不覆盖已有安装。

管理员预先安全分发 `/etc/netmonitor/agent.token`（仅本机令牌，0600）和 `/etc/netmonitor/release-public.pem`（PKIX PEM Ed25519 公钥），创建 root 所有的 0600 `/etc/netmonitor/agent.env`：

```ini
SERVER_URL=https://monitor.example.internal
HOST_ID=registered-host-id
# 可选：私有 CA，文件应由 root 管理
SSL_CERT_FILE=/etc/netmonitor/ca.pem
```

配置完成后执行 `systemctl enable --now netmonitor-agent netmonitor-updater`。Agent 以 root 运行以采集 eBPF；更新器以 root 切换版本并重启 Agent。不要赋予普通用户修改安装目录、unit、环境文件或公钥的权限。更新器仍须对制品进行独立验签，导入清单不表示升级已成功。

`bash deploy/acceptance.sh` 执行 Go 测试、构建与本地授权/幂等接口验收。`PROBE_EBPF=1 BUILD_WEB=1 bash deploy/acceptance.sh` 额外实际探测 eBPF 并构建前端。eBPF 探测须在适配 Linux 内核和权限下运行；脚本不会执行真实升级。`ACCEPTANCE_PORT` 可覆盖默认 loopback 18080 端口。临时目录保留测试凭据、数据库与日志供核验，请验收后按本机安全流程清理。
