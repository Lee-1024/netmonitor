import {eventColumns} from './eventColumns';

type EventRow = Record<string, unknown>;

export function EventTable({rows, onInspect}: {rows: EventRow[]; onInspect: (row: EventRow) => void}) {
  return <div className="event-table-wrap" role="region" aria-label="事件检索结果">
    <table className="event-results">
      <thead><tr><th scope="col">主机 / 类型</th><th scope="col">通信端点</th><th scope="col">摘要</th><th scope="col">接收时间</th><th scope="col">详情</th></tr></thead>
      <tbody>{rows.map(row => {
        const fields = eventColumns(row);
        const dns = row.kind === 'dns_packet';
        const udp = row.kind === 'udp_flow';
        const time = typeof row.received_at === 'string' ? new Date(row.received_at) : null;
        return <tr key={JSON.stringify([row.host_id, row.id])}>
          <td><strong>{String(row.host_id ?? '—')}</strong><div>{String(row.kind ?? '—')}</div></td>
          <td><div>{dns ? '来源' : '本地'} {String((dns ? fields.dns_source : fields.local_endpoint) ?? '—')}</div>
            <div>{dns ? '目的' : '对端'} {String((dns ? fields.dns_destination : fields.remote_endpoint) ?? '—')}</div></td>
          <td>{dns ? <>
            {fields.dns_transaction != null && <div>DNS ID {String(fields.dns_transaction)}</div>}
            {String(fields.dns_detail ?? '—')}
          </> : udp ? <>
            <div>{String(fields.udp_direction ?? '—')}</div>
            <div>{String(fields.udp_datagrams ?? '—')} 个数据报 · {String(fields.udp_bytes ?? '—')} B 载荷</div>
            {typeof fields.udp_owners === 'string' && fields.udp_owners && <div>快照候选进程 {fields.udp_owners}</div>}
          </> : String(fields.associated_process ?? '—')}</td>
          <td>{time && Number.isFinite(time.getTime()) ? <><div>{time.toLocaleDateString('zh-CN')}</div><div>{time.toLocaleTimeString('zh-CN')}</div></> : '—'}</td>
          <td><button className="small" onClick={() => onInspect(row)}>查看 JSON</button></td>
        </tr>;
      })}</tbody>
    </table>
  </div>;
}
