import {useEffect, useState} from 'react';

type Row = Record<string, unknown>;
type Event = {id: string; host_id: string; received_at: string; payload: Row};
type Mode = 'connections' | 'services' | 'trends' | 'udp';
type Props = {
  mode: Mode;
  hosts: Row[];
  revision: number;
  credential: string;
  request: (path: string, init?: RequestInit) => Promise<{items: Event[]; next_cursor: string}>;
};

const show = (value: unknown) => String(value ?? '—');
const time = (value: string) => new Date(value).toLocaleString('zh-CN');

function LatestUDP({hosts, host}: {hosts: Row[]; host: string}) {
  return <div className="network-note">
    <h2>最近心跳快照</h2>
    {hosts.filter(item => !host || show(item.host_id) === host).map(item => {
      const status = (item.capabilities as {udp_snapshot?: Row} | undefined)?.udp_snapshot;
      const endpoints = Array.isArray(status?.endpoints) ? status.endpoints as Row[] : [];
      return <section key={show(item.host_id)}>
        <p>{show(item.host_id)} · {show(item.status)} · {status
          ? `${time(show(status.sampled_at))} · ${status.read_failed ? '读取失败' : `发现 ${show(status.found)}，入队 ${show(status.queued)}`}`
          : '尚未收到快照状态'}</p>
        {endpoints.length > 0 && <div className="table-wrap"><table>
          <thead><tr><th>本地端点</th><th>已关联对端</th><th>进程</th></tr></thead>
          <tbody>{endpoints.map((endpoint, index) => <tr key={index}>
            <td>{show(endpoint.local)}</td>
            <td>{endpoint.state === 'connected' ? show(endpoint.remote) : '—'}</td>
            <td>{(Array.isArray(endpoint.owners) ? endpoint.owners.map(actor).filter(Boolean).join(' / ') : '') || '—'}</td>
          </tr>)}</tbody>
        </table></div>}
        {Number(status?.found) > endpoints.length && <p>当前心跳包含 {endpoints.length} 条端点明细。</p>}
      </section>;
    })}
  </div>;
}

function actor(value: unknown) {
  if (!value || typeof value !== 'object') return '';
  const {comm, pid} = value as Row;
  return [comm, pid == null ? '' : `PID ${pid}`].filter(Boolean).join(' ');
}

export function NetworkView({mode, hosts, revision, credential, request}: Props) {
  const [host, setHost] = useState('');
  const [process, setProcess] = useState('');
  const [direction, setDirection] = useState('');
  const [cursor, setCursor] = useState('');
  const [data, setData] = useState<{items: Event[]; next_cursor: string}>();
  const [error, setError] = useState('');
  useEffect(() => {
    if (!credential) return;
    const controller = new AbortController();
    setData(undefined);
    setError('');
    const params = new URLSearchParams({
      kind: mode === 'udp' ? 'udp_snapshot' : mode === 'services' ? 'tcp_snapshot' : 'connection_summary',
      host_id: host, limit: mode === 'connections' ? '100' : '500', before: cursor,
      process, direction,
    });
    if (mode === 'services') params.set('state', 'listen');
    if (mode === 'trends') params.set('from', new Date(Date.now() - 86400000).toISOString());
    request('events?' + params, {signal: controller.signal}).then(result => {
      if (!controller.signal.aborted) setData(result);
    }).catch(error => {
      if (!controller.signal.aborted) setError(error.message);
    });
    return () => controller.abort();
    // credential 变化时重新加载，request 闭包随父页面渲染重建。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, host, process, direction, cursor, revision, credential]);

  const items = data?.items ?? [];
  return <section className="panel">
    <div className="filters">
      <label>主机<select value={host} onChange={e => {setHost(e.target.value); setCursor('');}}>
        <option value="">全部主机</option>
        {hosts.map(item => <option key={show(item.host_id)}>{show(item.host_id)}</option>)}
      </select></label>
      {mode === 'connections' && <>
        <label>进程名或 PID<input type="search" maxLength={64} value={process} onChange={e => {
          setProcess(e.target.value); setCursor('');
        }}/></label>
        <label>方向<select value={direction} onChange={e => {setDirection(e.target.value); setCursor('');}}>
          <option value="">全部方向</option><option value="out">出站</option>
          <option value="in">入站</option><option value="unknown">未识别</option>
        </select></label>
      </>}
    </div>
    {mode === 'udp' && credential && <LatestUDP hosts={hosts} host={host}/>}
    {error ? <p className="network-note" role="alert">{error}</p> :
      !credential ? <p className="network-note">请先配置管理凭据。</p> :
      !data ? <p className="network-note" role="status">正在读取…</p> :
      mode === 'trends' ? <Trends items={items} truncated={Boolean(data.next_cursor)}/> :
      <>
        {mode === 'udp' && <h2 className="network-note">已入库的历史快照</h2>}
        {mode === 'services' && <p className="network-note">按 Agent 上报的 TCP 监听快照展示，时间为服务端接收时间。</p>}
        {!items.length ? <p className="network-note">暂无匹配记录。</p> :
          <div className="table-wrap"><table>
            <thead><tr><th>主机</th><th>本地端点</th>
              {mode === 'udp' && <th>已关联对端</th>}{mode === 'connections' && <><th>对端</th><th>方向</th></>}
              <th>进程</th><th>接收时间</th></tr></thead>
            <tbody>{items.map(({id, host_id, payload, received_at}) => <tr key={host_id + ':' + id}>
              <td>{host_id}</td><td>{show(payload.local)}</td>
              {mode === 'udp' && <td>{payload.state === 'connected' ? show(payload.remote) : '—'}</td>}{mode === 'connections' && <><td>{show(payload.remote)}</td>
                <td>{payload.initiator ? '出站' : payload.receiver ? '入站' : '未识别'}</td></>}
              <td>{[actor(payload.initiator), actor(payload.receiver),
                ...(Array.isArray(payload.owners) ? payload.owners.map(actor) : [])].filter(Boolean).join(' / ') || '—'}</td>
              <td>{time(received_at)}</td>
            </tr>)}</tbody>
          </table></div>}
        <div className="pagination">
          <button disabled={!cursor} onClick={() => setCursor('')}>回到最新</button>
          <button disabled={!data.next_cursor} onClick={() => setCursor(data.next_cursor)}>更早的记录</button>
        </div>
      </>}
  </section>;
}

function Trends({items, truncated}: {items: Event[]; truncated: boolean}) {
  const hours = new Map<string, number>();
  const peers = new Map<string, number>();
  for (const item of items) {
    const hour = item.received_at.slice(0, 13) + ':00Z';
    hours.set(hour, (hours.get(hour) ?? 0) + 1);
    const remote = item.payload.remote;
    if (typeof remote === 'string' && remote) {
      const peer = remote.replace(/:\d+$/, '');
      peers.set(peer, (peers.get(peer) ?? 0) + 1);
    }
  }
  const max = Math.max(1, ...hours.values());
  return <div className="network-note">
    <p>近 24 小时已收到的连接摘要，{truncated ? '取最近 500 条' : `共 ${items.length} 条`}。</p>
    {items.length > 0 && <div className="network-charts">
      <section><h2>每小时连接摘要</h2>
        {[...hours].sort(([a], [b]) => a.localeCompare(b)).map(([hour, count]) =>
          <div className="trend-row" key={hour}><span>{time(hour)}</span><meter aria-label={time(hour)} min={0} max={max} value={count}/><strong>{count}</strong></div>)}
      </section>
      <section><h2>活跃对端</h2><ol>
        {[...peers].sort((a, b) => b[1] - a[1]).slice(0, 10).map(([peer, count]) =>
          <li key={peer}>{peer} · {count} 条</li>)}
      </ol></section>
    </div>}
  </div>;
}
