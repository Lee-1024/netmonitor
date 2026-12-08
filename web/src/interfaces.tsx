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
    {hosts.length === 0 ? <p className="network-note">暂无主机。</p> :
      <div className="table-wrap"><table>
        <thead><tr><th>主机</th><th>状态</th>{fields.map(([key, label]) => <th key={key}>{label}</th>)}</tr></thead>
        <tbody>{hosts.map(host => {
          const capabilities = host.capabilities as Partial<Record<'tcp_metrics' | 'udp_metrics' | 'udp6_metrics', Host>> | undefined;
          return <tr key={String(host.host_id)}>
            <td>{String(host.host_id)}</td><td>{String(host.status ?? '—')}</td>
            {fields.map(([field]) => {
              const value = capabilities?.[key]?.[field];
              return <td key={field}>{typeof value === 'number' ? number.format(value) : '—'}</td>;
            })}
          </tr>;
        })}</tbody>
      </table></div>}
  </section>)}<section className="panel" aria-label="网卡速率">
    <p className="network-note">速率来自 Agent 最近两次网卡采样。采样随心跳上报，通常间隔 30 秒。</p>
    {rows.length === 0 ? <p className="network-note">暂无网卡采样。</p> :
      <div className="table-wrap"><table>
        <thead><tr><th>主机</th><th>网卡</th><th>状态</th><th>最近心跳</th>
          {columns.map(([key, label]) => <th key={key}>{label}</th>)}
        </tr></thead>
        <tbody>{rows.map(({host, item}) => <tr key={String(host.host_id) + ':' + String(item.name)}>
          <td>{String(host.host_id)}</td><td>{String(item.name)}</td><td>{String(host.status ?? '—')}</td>
          <td>{typeof host.last_seen === 'string' ? new Date(host.last_seen).toLocaleString('zh-CN') : '—'}</td>
          {columns.map(([key]) => {
            const value = item[key];
            return <td key={key}>{typeof value === 'number' ? number.format(value) : '—'}</td>;
          })}
        </tr>)}</tbody>
      </table></div>}
  </section></>;
}
