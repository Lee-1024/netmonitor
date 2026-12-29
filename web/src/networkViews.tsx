import {ProcessDetail} from './ProcessDetail';
import { LocalDateTime } from "./LocalDateTime";
import { Button, Popover, Collapse, Form, Input, Progress, Select, Table } from "antd";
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
import {displayTime as time,readView,saveView,viewHash} from './viewState';

function Evidence({host,candidate,range}:{host:string;candidate:Row;range:{from:string;to:string}}){
  if(typeof candidate?.domain!=='string'||!candidate.domain)return null;
  const confidence: Record<string,string>={client_address:'同一客户端地址',host_only:'仅主机级匹配',shared_address:'多个域名共享地址'};
  const source: Record<string,string>={matched_dns:'查询与应答匹配',local_stub:'本地解析器'};
  const path=viewHash(2,{host_id:host,kind:'dns_packet',dns_domain:candidate.domain,...range});
  return <Popover trigger="click" title={candidate.domain} content={<>
    <p>解析器 {show(candidate.resolver)} · {show(candidate.transport)}</p>
    <p>{source[String(candidate.source)]??'来源未知'} · {confidence[String(candidate.confidence)]??'关联范围未知'}</p>
    <p>观测于 {time(String(candidate.observed_at))}<br/>过期于 {time(String(candidate.expires_at))}</p>
    <a href={path}>检索同主机 DNS 报文</a>
  </>}>
    <Button type="link" size="small">{candidate.domain}</Button>
  </Popover>
}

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
        {endpoints.length > 0 && <Table className="data-table" size="small" pagination={false}
          dataSource={endpoints.map((endpoint, key) => ({endpoint, key}))}
          columns={[
            {title: '本地端点', render: (_, {endpoint}) => show(endpoint.local)},
            {title: '已关联对端', render: (_, {endpoint}) => endpoint.state === 'connected' ? show(endpoint.remote) : '—'},
            {title: '进程', render: (_, {endpoint}) => (Array.isArray(endpoint.owners) ? endpoint.owners.map(actor).filter(Boolean).join(' / ') : '') || '—'},
          ]}/>}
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
  const [{page,fields:f}]=useState(()=>readView(location.hash));
  const [host, setHost] = useState(f.host_id??'');
  const [windowHours, setWindowHours] = useState(f.window_hours??'24');
  const [process, setProcess] = useState(f.process??'');
  const processKey = /^[a-f0-9]{64}$/i.test(process.trim()) ? process.trim() : '';
  const [direction, setDirection] = useState(f.direction??'');
  const [domain, setDomain] = useState(f.domain??'');
  const [outcome, setOutcome] = useState(f.outcome??'');
  const [pagesSeen, setPagesSeen] = useState(['']);
  const cursor = pagesSeen.at(-1) ?? '';
  const [from, setFrom] = useState(f.from??'');
  const [to, setTo] = useState(f.to??'');
  const [range, setRange] = useState({from, to});
  useEffect(()=>saveView(page,{host_id:host,window_hours:windowHours,process,direction,domain,outcome,...range}),[page,host,windowHours,process,direction,domain,outcome,range]);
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
      tcp_outcome: outcome, dns_domain: mode === 'connections' ? domain.trim() : '',
    });
    if (mode === 'connections' && domain.trim()) params.set('dns_match', 'contains');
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
  }, [mode, host, process, direction, outcome, domain, cursor, revision, credential, windowHours, range]);

  const items = data && 'items' in data ? data.items : [];
  return <section className="panel">
    <div className={mode === 'connections' ? 'network-toolbar connection-toolbar' : 'network-toolbar'}>
    <div className="filters network-filters">
      <label className="field-select">主机<Select aria-label="主机" showSearch={{optionFilterProp: "label"}} value={host} onChange={value => {setHost(value); setPagesSeen(['']);}}
 options={[{value: "", label: "全部主机"}, ...hosts.map(item => ({value: show(item.host_id), label: show(item.host_id)}))]}/></label>
      {mode === 'trends' && <label className="field-compact">时间范围<Select aria-label="时间范围" value={windowHours} onChange={value => setWindowHours(value)}
 options={[{value: "1", label: "最近 1 小时"}, {value: "6", label: "最近 6 小时"}, {value: "24", label: "最近 24 小时"}]}/></label>}{mode === 'connections' && <>
        <label className="field-text">进程名、PID 或进程标识<Input type="search" maxLength={64} value={process} onChange={e => {
          setProcess(e.target.value); setPagesSeen(['']);
        }}/></label>
        <label className="field-text">DNS 或 HTTP Host<Input type="search" placeholder="域名或关键词，如 baidu" maxLength={254} value={domain} onChange={e => {
          setDomain(e.target.value); setPagesSeen(['']);
        }}/></label>
        <label className="field-compact">方向<Select aria-label="方向" value={direction} onChange={value => {setDirection(value); setPagesSeen(['']);}}
 options={[{value: "", label: "全部方向"}, {value: "out", label: "出站"}, {value: "in", label: "入站"}, {value: "unknown", label: "未识别"}]}/></label>
        <label className="field-select">TCP 建立状态
        <Select aria-label="TCP 建立状态" value={outcome} onChange={value => {
          setOutcome(value);
          setPagesSeen(['']);
        }}
 options={[{value: "", label: "全部状态"}, {value: "established_observed", label: "已观测到建立"}, {value: "establishment_not_observed", label: "未观测到建立"}]}/>
      </label>
      </>}
    </div>
    {mode === 'connections' && <Collapse ghost size="small" items={[{key: "time", label: "接收时间范围", children: <Form className="event-filters connection-time-filters" onFinish={() => {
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
        <label className="field-time">接收时间起（本地）<LocalDateTime value={from} onChange={setFrom}/></label>
        <label className="field-time">接收时间止（不含）<LocalDateTime value={to} onChange={setTo}/></label>
        <div className="event-filter-actions"><Button type="primary" htmlType="submit">应用时间范围</Button></div>
      </div>
      {rangeError && <p role="alert">{rangeError}</p>}
    </Form>}]} />}
    </div>
    {mode==='connections'&&<p className="network-note">TCP 字节来自关闭时的内核计数，重传以段计。缺失计数显示为“—”。点击候选域名可核对解析证据，候选域名不能证明实际访问。</p>}
    {mode === 'udp' && credential && <LatestUDP hosts={hosts} host={host}/>}
    {error ? <p className="network-note" role="alert">{error}</p> :
      !credential ? <p className="network-note">请先配置管理凭据。</p> :
      !data ? <p className="network-note" role="status">正在读取…</p> :
      'hours' in data ? <Trends {...data}/> :
      <>
        {mode === 'udp' && <h2 className="network-note">已入库的历史快照</h2>}
        {mode === 'services' && <p className="network-note">按 Agent 上报的 TCP 监听快照展示，时间为服务端接收时间。</p>}
        <Table className="data-table" size="small" pagination={false} dataSource={items}
          rowKey={item => JSON.stringify([item.host_id, item.id])}
          columns={[
            {title: '主机', dataIndex: 'host_id'},
            {title: '本地端点', render: (_, {payload}) => show(payload.local)},
            ...(mode === 'udp' ? [{title: '已关联对端', render: (_: unknown, {payload}: typeof items[number]) => payload.state === 'connected' ? show(payload.remote) : '—'}] : []),
            ...(mode === 'connections' ? [
              {title: '对端', render: (_: unknown, {payload}: typeof items[number]) => show(payload.remote)},
              {title: 'HTTP 首请求', render: (_: unknown, {payload}: typeof items[number]) => [payload.http_method, payload.http_host].filter(value => typeof value === 'string' && value).join(' · ') || '—'},
              {title: 'DNS 候选域名', render: (_: unknown, {payload,host_id}: typeof items[number]) =>
                Array.isArray(payload.dns_candidates)&&payload.dns_candidates.length ? payload.dns_candidates.map((candidate,i) => <Evidence key={i} host={host_id} candidate={candidate} range={range}/>) : '—'},
              {title: '方向', render: (_: unknown, {payload}: typeof items[number]) => payload.initiator ? '出站' : payload.receiver ? '入站' : '未识别'},
              {title: 'TCP 建立', render: (_: unknown, {payload}: typeof items[number]) => {
                if (payload.outcome === 'establishment_not_observed') return '未观测到建立';
                if (payload.outcome !== 'established_observed') return '—';
                const duration = payload.connect_duration_ns;
                return typeof duration === 'number' && duration >= 0
                  ? '已建立 · ' + (duration / 1e6).toLocaleString('zh-CN', {maximumFractionDigits: 3}) + ' ms'
                  : '已观测到建立';
              }},
              {title: 'TCP 发送（B）', render: (_: unknown, {payload}: typeof items[number]) => show((payload.tcp_bytes as {sent?: number} | undefined)?.sent)},
              {title: '重传段数', render: (_: unknown, {payload}: typeof items[number]) => show((payload.tcp_bytes as {retransmitted_segments?: number} | undefined)?.retransmitted_segments)},
              {title: 'TCP 接收（B）', render: (_: unknown, {payload}: typeof items[number]) => show((payload.tcp_bytes as {received?: number} | undefined)?.received)},
            ] : []),
            {title: '进程', render: (_, {payload,host_id}) => {
              const actors = [payload.initiator, payload.receiver, ...(Array.isArray(payload.owners) ? payload.owners : [])]
                .map(value => ({name: actor(value), key: actorKey(value)})).filter(value => value.name);
              return actors.length ? actors.map(({name, key}, index) => <span key={index}>
                {index > 0 && ' / '}
                {mode === 'connections' && key
                  ? <><Button type="link" size="small" title={key} onClick={() => {setProcess(key); setPagesSeen(['']);}}>{name}</Button><ProcessDetail host={host_id} identity={key} from={range.from} to={range.to} request={request}/></>
                  : name}
              </span>) : '—';
            }},
            {title: '接收时间', render: (_, {received_at}) => time(received_at)},
          ]}
        />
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
          <div className="trend-row" key={key}><span>{time(key)}</span><Progress aria-label={time(key)} percent={count / max * 100} showInfo={false} size="small"/><strong>{count}</strong></div>)}
      </section>
      <section><h2>活跃对端（含端口）</h2><ol>
        {peers.map(({key, count}) => <li key={key}>{key} · {count} 条</li>)}
      </ol></section>
    </div>}
    {services && <section>
      <h2>进程与服务排行</h2>
      <p>按本机进程短名称和服务端地址合并临时端口，展示方向明确的前 20 组。</p>
      <Table className="data-table" size="small" pagination={false} dataSource={services}
        rowKey={item => JSON.stringify([item.host_id, item.process, item.direction, item.endpoint])}
        columns={[
          {title: '主机', dataIndex: 'host_id'}, {title: '本机进程', dataIndex: 'process'},
          {title: '方向', render: (_, item) => item.direction === 'out' ? '出站' : '入站'},
          {title: '服务端地址', dataIndex: 'endpoint'},
          {title: '摘要数', render: (_, item) => item.count.toLocaleString('zh-CN')},
        ]}/>
    </section>}
    {pairs.length > 0 && <section>
      <h2>通信关系排行</h2>
      <p>按主机和两端地址（含端口）统计，最多显示 20 组。</p>
      <Table className="data-table" size="small" pagination={false} dataSource={pairs}
        rowKey={pair => JSON.stringify([pair.host_id, pair.local, pair.remote])}
        columns={[
          {title: '主机', dataIndex: 'host_id'}, {title: '本地端点', dataIndex: 'local'},
          {title: '对端', dataIndex: 'remote'},
          {title: '连接摘要数', render: (_, pair) => pair.count.toLocaleString('zh-CN')},
        ]}/>
    </section>}
  </div>;
}
