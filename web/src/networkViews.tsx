import {useEffect, useState} from 'react';
import {Pagination} from './Pagination';

type Row = Record<string, unknown>;
type Event = {id: string; host_id: string; received_at: string; payload: Row};
type TrendCount = {key: string; count: number};
type CommunicationPair = {host_id: string; local: string; remote: string; count: number};
type ServiceTrend = {host_id: string; direction: 'in' | 'out'; process: string; endpoint: string; count: number};
type TrendData = {hours: TrendCount[]; peers: TrendCount[]; pairs?: CommunicationPair[]; services?: ServiceTrend[]; window_hours: number};
type EventData = {items: Event[]; next_cursor: string};
type Mode = 'connections' | 'services' | 'trends' | 'udp';
type Props = {
  mode: Mode;
  hosts: Row[];
  revision: number;
  credential: string;
  request: (path: string, init?: RequestInit) => Promise<EventData | TrendData>;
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

function actorKey(value: unknown): string | undefined {
  if (!value || typeof value !== 'object') return undefined;
  const key = (value as Row).process_key;
  return typeof key === 'string' && /^[a-f0-9]{64}$/i.test(key) ? key : undefined;
}

function actor(value: unknown) {
  if (!value || typeof value !== 'object') return '';
  const {comm, pid} = value as Row;
  return [comm, pid == null ? '' : `PID ${pid}`].filter(Boolean).join(' ');
}

export function NetworkView({mode, hosts, revision, credential, request}: Props) {
  const [host, setHost] = useState('');
  const [windowHours, setWindowHours] = useState('24');
  const [process, setProcess] = useState('');
  const processKey = /^[a-f0-9]{64}$/i.test(process.trim()) ? process.trim() : '';
  const [direction, setDirection] = useState('');
  const [outcome, setOutcome] = useState('');
  const [pagesSeen, setPagesSeen] = useState(['']);
  const cursor = pagesSeen.at(-1) ?? '';
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [range, setRange] = useState({from: '', to: ''});
  const [rangeError, setRangeError] = useState('');
  const [data, setData] = useState<EventData | TrendData>();
  const [error, setError] = useState('');
  useEffect(() => {
    if (!credential) return;
    const controller = new AbortController();
    setData(undefined);
    setError('');
    const params = new URLSearchParams({
      kind: mode === 'udp' ? 'udp_snapshot' : mode === 'services' ? 'tcp_snapshot' : 'connection_summary',
      host_id: host, limit: mode === 'connections' ? '100' : '500', before: cursor, ...range,
      process: processKey ? '' : process.trim(), process_key: processKey, direction,
      tcp_outcome: outcome,
    });
    if (mode === 'services') params.set('state', 'listen');
    const path = mode === 'trends' ? 'connection-trends?' + new URLSearchParams({host_id: host, window_hours: windowHours}) : 'events?' + params;
    request(path, {signal: controller.signal}).then(result => {
      if (!controller.signal.aborted) setData(result);
    }).catch(error => {
      if (!controller.signal.aborted) setError(error.message);
    });
    return () => controller.abort();
    // credential 变化时重新加载，request 闭包随父页面渲染重建。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, host, process, direction, outcome, cursor, revision, credential, windowHours, range]);

  const items = data && 'items' in data ? data.items : [];
  return <section className="panel">
    <div className={mode === 'connections' ? 'network-toolbar connection-toolbar' : 'network-toolbar'}>
    <div className="filters network-filters">
      <label className="field-select">主机<select value={host} onChange={e => {setHost(e.target.value); setPagesSeen(['']);}}>
        <option value="">全部主机</option>
        {hosts.map(item => <option key={show(item.host_id)}>{show(item.host_id)}</option>)}
      </select></label>
      {mode === 'trends' && <label className="field-compact">时间范围<select value={windowHours} onChange={e => setWindowHours(e.target.value)}><option value="1">最近 1 小时</option><option value="6">最近 6 小时</option><option value="24">最近 24 小时</option></select></label>}{mode === 'connections' && <>
        <label className="field-text">进程名、PID 或进程标识<input type="search" maxLength={64} value={process} onChange={e => {
          setProcess(e.target.value); setPagesSeen(['']);
        }}/></label>
        <label className="field-compact">方向<select value={direction} onChange={e => {setDirection(e.target.value); setPagesSeen(['']);}}>
          <option value="">全部方向</option><option value="out">出站</option>
          <option value="in">入站</option><option value="unknown">未识别</option>
        </select></label>
        <label className="field-select">TCP 建立状态
        <select value={outcome} onChange={event => {
          setOutcome(event.target.value);
          setPagesSeen(['']);
        }}>
          <option value="">全部状态</option>
          <option value="established_observed">已观测到建立</option>
          <option value="establishment_not_observed">未观测到建立</option>
        </select>
      </label>
      </>}
    </div>
    {mode === 'connections' && <details className="advanced-filters connection-advanced"><summary>接收时间范围</summary><form className="event-filters connection-time-filters" onSubmit={event => {
      event.preventDefault();
      const start = from ? new Date(from) : null;
      const end = to ? new Date(to) : null;
      if ((start && !Number.isFinite(start.getTime())) ||
          (end && !Number.isFinite(end.getTime())) || (start && end && start >= end)) {
        setRangeError('请输入有效的时间范围，结束时间须晚于开始时间。');
        return;
      }
      setRangeError('');
      setPagesSeen(['']);
      setRange({from: start?.toISOString() ?? '', to: end?.toISOString() ?? ''});
    }}>
      <div className="event-filter-grid">
        <label className="field-time">接收时间起（本地）<input type="datetime-local" value={from} onChange={event => setFrom(event.target.value)}/></label>
        <label className="field-time">接收时间止（不含）<input type="datetime-local" value={to} onChange={event => setTo(event.target.value)}/></label>
        <div className="event-filter-actions"><button>应用时间范围</button></div>
      </div>
      {rangeError && <p role="alert">{rangeError}</p>}
    </form></details>}
    </div>
    {mode === 'udp' && credential && <LatestUDP hosts={hosts} host={host}/>}
    {error ? <p className="network-note" role="alert">{error}</p> :
      !credential ? <p className="network-note">请先配置管理凭据。</p> :
      !data ? <p className="network-note" role="status">正在读取…</p> :
      'hours' in data ? <Trends {...data}/> :
      <>
        {mode === 'udp' && <h2 className="network-note">已入库的历史快照</h2>}
        {mode === 'services' && <p className="network-note">按 Agent 上报的 TCP 监听快照展示，时间为服务端接收时间。</p>}
        {!items.length ? <p className="network-note">暂无匹配记录。</p> :
          <div className="table-wrap"><table>
            <thead><tr><th>主机</th><th>本地端点</th>
              {mode === 'udp' && <th>已关联对端</th>}{mode === 'connections' && <><th>对端</th><th>DNS 候选域名</th><th>方向</th><th>TCP 建立</th><th>TCP 发送（B）</th><th>TCP 接收（B）</th></>}
              <th>进程</th><th>接收时间</th></tr></thead>
            <tbody>{items.map(({id, host_id, payload, received_at}) => <tr key={host_id + ':' + id}>
              <td>{host_id}</td><td>{show(payload.local)}</td>
              {mode === 'udp' && <td>{payload.state === 'connected' ? show(payload.remote) : '—'}</td>}{mode === 'connections' && <><td>{show(payload.remote)}</td>
                <td>{Array.isArray(payload.dns_candidates) ? payload.dns_candidates.map(candidate => candidate?.domain).filter(name => typeof name === 'string').join('、') || '—' : '—'}</td>
                <td>{payload.initiator ? '出站' : payload.receiver ? '入站' : '未识别'}</td>
                <td>{payload.outcome === 'established_observed' ? <>
                  已观测到建立
                  {typeof payload.connect_duration_ns === 'number' && payload.connect_duration_ns >= 0 &&
                    <div>{(payload.connect_duration_ns / 1e6).toLocaleString('zh-CN', {maximumFractionDigits: 3})} ms</div>}
                </> : payload.outcome === 'establishment_not_observed' ? '未观测到建立' : '—'}</td>
                <td>{show((payload.tcp_bytes as {sent?: number} | undefined)?.sent)}</td>
                <td>{show((payload.tcp_bytes as {received?: number} | undefined)?.received)}</td></>}
              <td>{(() => {
                const values = [payload.initiator, payload.receiver, ...(Array.isArray(payload.owners) ? payload.owners : [])]
                  .map(value => ({name: actor(value), key: actorKey(value)}))
                  .filter(value => value.name);
                if (!values.length) return '—';
                return values.map(({name, key}, index) => <span key={index}>
                  {index > 0 && ' / '}
                  {mode === 'connections' && key
                    ? <button className="small" title={key} onClick={() => {setProcess(key); setPagesSeen(['']);}}>{name}</button>
                    : name}
                </span>);
              })()}</td>
              <td>{time(received_at)}</td>
            </tr>)}</tbody>
          </table></div>}
        <Pagination page={pagesSeen.length} next={data.next_cursor}
          onFirst={() => setPagesSeen([''])}
          onPrevious={() => setPagesSeen(current => current.slice(0, -1))}
          onNext={() => setPagesSeen(current => [...current, data.next_cursor])}/>
      </>}
  </section>;
}

function Trends({hours, peers, pairs = [], services, window_hours}: TrendData) {
  const max = Math.max(1, ...hours.map(bucket => bucket.count));
  const total = hours.reduce((sum, bucket) => sum + bucket.count, 0);
  return <div className="network-note">
    <p>近 {window_hours} 小时收到的连接摘要共 {total.toLocaleString('zh-CN')} 条。</p>
    {total > 0 && <div className="network-charts">
      <section><h2>每小时连接摘要</h2>
        {hours.map(({key, count}) =>
          <div className="trend-row" key={key}><span>{time(key)}</span><meter aria-label={time(key)} min={0} max={max} value={count}/><strong>{count}</strong></div>)}
      </section>
      <section><h2>活跃对端（含端口）</h2><ol>
        {peers.map(({key, count}) => <li key={key}>{key} · {count} 条</li>)}
      </ol></section>
    </div>}
    {services && <section>
      <h2>进程与服务排行</h2>
      <p>按本机进程短名称和服务端地址合并临时端口，展示方向明确的前 20 组。</p>
      {services.length === 0 ? <p>所选时段暂无可归属的连接摘要。</p> :
        <div className="table-wrap"><table>
          <thead><tr><th>主机</th><th>本机进程</th><th>方向</th><th>服务端地址</th><th>摘要数</th></tr></thead>
          <tbody>{services.map(item => <tr key={JSON.stringify([item.host_id, item.process, item.direction, item.endpoint])}>
            <td>{item.host_id}</td><td>{item.process}</td>
            <td>{item.direction === 'out' ? '出站' : '入站'}</td>
            <td>{item.endpoint}</td><td>{item.count.toLocaleString('zh-CN')}</td>
          </tr>)}</tbody>
        </table></div>}
    </section>}
    {pairs.length > 0 && <section>
      <h2>通信关系排行</h2>
      <p>按主机和两端地址（含端口）统计，最多显示 20 组。</p>
      <div className="table-wrap"><table>
        <thead><tr><th>主机</th><th>本地端点</th><th>对端</th><th>连接摘要数</th></tr></thead>
        <tbody>{pairs.map(pair => <tr key={JSON.stringify([pair.host_id, pair.local, pair.remote])}>
          <td>{pair.host_id}</td><td>{pair.local}</td><td>{pair.remote}</td>
          <td>{pair.count.toLocaleString('zh-CN')}</td>
        </tr>)}</tbody>
      </table></div>
    </section>}
  </div>;
}
