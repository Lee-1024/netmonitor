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

export function Interfaces({hosts}: {hosts: Host[]}) {
  const rows = hosts.flatMap(host => {
    const capabilities = host.capabilities as {interfaces?: unknown} | undefined;
    const interfaces = capabilities?.interfaces;
    if (!Array.isArray(interfaces)) return [];
    return interfaces
      .filter((item): item is Host => item != null && typeof item.name === 'string')
      .map(item => ({host, item}));
  });
  return <><section className="panel" aria-label="TCP 质量">
    <div className="panel-head"><h2>TCP 质量</h2></div>
    <p className="network-note">统计范围为 Agent 所在的网络命名空间。</p>
    {hosts.length === 0 ? <p className="network-note">暂无主机。</p> :
      <div className="table-wrap"><table>
        <thead><tr><th>主机</th><th>状态</th>{tcpColumns.map(([key, label]) => <th key={key}>{label}</th>)}</tr></thead>
        <tbody>{hosts.map(host => {
          const capabilities = host.capabilities as {tcp_metrics?: Host} | undefined;
          return <tr key={String(host.host_id)}>
            <td>{String(host.host_id)}</td><td>{String(host.status ?? '—')}</td>
            {tcpColumns.map(([key]) => {
              const value = capabilities?.tcp_metrics?.[key];
              return <td key={key}>{typeof value === 'number' ? number.format(value) : '—'}</td>;
            })}
          </tr>;
        })}</tbody>
      </table></div>}
  </section><section className="panel" aria-label="网卡速率">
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
