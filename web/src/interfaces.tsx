import { Table } from 'antd';
type Host = Record<string, unknown>;

const columns = [
  ['rx_bytes_per_second', '接收 B/s'],
  ['tx_bytes_per_second', '发送 B/s'],
  ['rx_errors_per_second', '接收错误/s'],
  ['tx_errors_per_second', '发送错误/s'],
  ['rx_drops_per_second', '接收丢包/s'],
  ['tx_drops_per_second', '发送丢包/s'],
];

const number = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 2});
const formatMetric = (value: unknown) => typeof value === 'number' ? number.format(value) : '—';
const tcpColumns = [
  ['established_sockets', '当前连接（含 CLOSE_WAIT）'],
  ['retransmits_per_second', '重传段/s'],
  ['attempt_failures_per_second', '连接尝试失败/s'],
  ['established_resets_per_second', '已建立连接重置/s'],
];
const udpColumns = [
  ['received_per_second', '接收数据报/s'],
  ['sent_per_second', '发送数据报/s'],
  ['receive_errors_per_second', '接收错误/s'],
  ['no_port_per_second', '目标端口未监听/s'],
  ['receive_buffer_errors_per_second', '接收缓冲区错误/s'],
  ['send_buffer_errors_per_second', '发送缓冲区错误/s'],
];

import {displayTime} from './viewState';
export function Interfaces({hosts}: {hosts: Host[]}) {
  const rows = hosts.flatMap(host => {
    const capabilities = host.capabilities as {interfaces?: unknown} | undefined;
    const interfaces = capabilities?.interfaces;
    if (!Array.isArray(interfaces)) return [];
    return interfaces
      .filter((item): item is Host => item != null && typeof item.name === 'string')
      .map(item => ({host, item}));
  });
  return <>{([
    ['TCP 质量', 'tcp_metrics', tcpColumns],
    ['UDP 质量（IPv4）', 'udp_metrics', udpColumns],
    ['UDP 质量（IPv6）', 'udp6_metrics', udpColumns],
  ] as const).map(([title, key, fields]) => <section className="panel" aria-label={title} key={key}>
    <div className="panel-head"><h2>{title}</h2></div>
    <p className="network-note">统计范围为 Agent 所在的网络命名空间。错误指标可能重叠。</p>
    <Table className="data-table" size="small" pagination={false} dataSource={hosts}
      rowKey={host => String(host.host_id)}
      columns={[
        {title: '主机', dataIndex: 'host_id'},
        {title: '状态', render: (_, host) => String(host.status ?? '—')},
        ...fields.map(([field, title]) => ({
          title, key: field,
          render: (_: unknown, host: Host) => formatMetric((host.capabilities as Record<string, Host> | undefined)?.[key]?.[field]),
        })),
      ]}
    />
  </section>)}<section className="panel" aria-label="网卡速率">
    <p className="network-note">速率来自 Agent 最近两次网卡采样。采样随心跳上报，通常间隔 30 秒。</p>
    <Table className="data-table" size="small" pagination={false} dataSource={rows}
      rowKey={({host, item}) => JSON.stringify([host.host_id, item.name])}
      columns={[
        {title: '主机', render: (_, {host}) => String(host.host_id)},
        {title: '网卡', render: (_, {item}) => String(item.name)},
        {title: '状态', render: (_, {host}) => String(host.status ?? '—')},
        {title: '最近心跳', render: (_, {host}) => typeof host.last_seen === 'string' ? displayTime(host.last_seen) : '—'},
        ...columns.map(([key, title]) => ({title, key, render: (_: unknown, {item}: {item: Host}) => formatMetric(item[key])})),
      ]}
    />
  </section></>;
}
