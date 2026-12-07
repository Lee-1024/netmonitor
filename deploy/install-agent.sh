#!/usr/bin/env bash
set -euo pipefail
# 仅首次安装；不覆盖现有版本或生成凭据。
[[ $EUID -eq 0 ]] || { echo '需要 root 权限' >&2; exit 1; }
source_dir=$(cd -- "$(dirname -- "$0")" && pwd -P)
bin_dir=$(realpath -- "${1:-$source_dir/../bin}")
[[ -f "$bin_dir/agent" && -f "$bin_dir/updater" ]] || { echo '缺少 Linux agent/updater 二进制' >&2; exit 1; }
for path in /opt/netmonitor /opt/netmonitor/versions /opt/netmonitor/versions/bootstrap /etc/netmonitor /var/lib/netmonitor; do
  [[ ! -L "$path" ]] || { echo "拒绝符号链接目录: $path" >&2; exit 1; }
done
[[ ! -e /opt/netmonitor/current && ! -L /opt/netmonitor/current && ! -e /opt/netmonitor/versions/bootstrap ]] || { echo '已有安装，拒绝覆盖；请使用签名升级' >&2; exit 1; }
install -d -m 0755 /opt/netmonitor/versions/bootstrap
install -d -m 0700 /etc/netmonitor /var/lib/netmonitor
install -m 0755 "$bin_dir/agent" /opt/netmonitor/versions/bootstrap/agent
install -m 0755 "$bin_dir/updater" /opt/netmonitor/updater
ln -s /opt/netmonitor/versions/bootstrap /opt/netmonitor/current
install -m 0644 "$source_dir/netmonitor-agent.service" /etc/systemd/system/netmonitor-agent.service
install -m 0644 "$source_dir/netmonitor-updater.service" /etc/systemd/system/netmonitor-updater.service
systemctl daemon-reload
if [[ -f /etc/netmonitor/agent.env && -f /etc/netmonitor/agent.token ]]; then
  systemctl enable --now netmonitor-agent.service
  if [[ -f /etc/netmonitor/release-public.pem ]]; then systemctl enable --now netmonitor-updater.service; fi
else
  echo '已安装但未启动。请配置 /etc/netmonitor/agent.env、agent.token 与 release-public.pem。'
fi
