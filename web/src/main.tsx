import zhCN from "antd/locale/zh_CN";
import { LocalDateTime } from "./LocalDateTime";
import { Alert, Button, Collapse, ConfigProvider, Empty, Form, Input, Modal, Select, Statistic, Table, Upload } from "antd";
import React, {useEffect,useState} from 'react';
import {createRoot} from 'react-dom/client';
import './style.css';
import {Pagination} from './Pagination';
import {Interfaces} from './interfaces';
import {NetworkView} from './networkViews';
import {useLiveStatus} from './useLiveStatus';
import {AccountGate, UsersPage} from './accounts';
import {HTTPAnalysis} from './HTTPAnalysis';
import {HostHealth,ProcessDetail} from './ProcessDetail';
import {EventTable} from './EventTable';
import {ConsoleLayout} from './ConsoleLayout';
import {JsonViewer} from './JsonViewer';
import {AgentConfig} from './AgentConfig';
type Row = Record<string, unknown>;
import {canOpen, displayTime as date, eventRange, readView, saveView, viewHash} from './viewState';
function RoutedApp(props:React.ComponentProps<typeof App>){
 const [route,change]=useState(location.hash);
 useEffect(()=>{const onHash=()=>change(location.hash);window.addEventListener('hashchange',onHash);return()=>window.removeEventListener('hashchange',onHash)},[]);
 return <App key={route} {...props}/>;
}
function App({username, accountControls,role}: {role?:string;username?: string; accountControls?: React.ReactNode}){
 const [{page,fields}]=useState(()=>readView(location.hash));
 const f=page===2?fields:{};
 const setPage=(target:number)=>{if(target!==page) location.hash=viewHash(target)};
 const [token,setToken]=useState(sessionStorage.getItem('netmonitor-token')||''),[draft,setDraft]=useState(token),[revision,refresh]=useState(0);
 const [hosts,setHosts]=useState<Row[]>([]),[events,setEvents]=useState<Row[]>([]),[releases,setReleases]=useState<Row[]>([]),[upgrades,setUpgrades]=useState<Row[]>([]),[stats,setStats]=useState<Row>({});
 const [dnsDomain,setDNSDomain]=useState(f.dns_domain??''),[dnsPhase,setDNSPhase]=useState(f.dns_phase??'');
 const [udpDirection,setUDPDirection]=useState(f.udp_direction??'');
 const [httpStatus,setHTTPStatus]=useState(f.http_status??'');
 const [processKey,setProcessKey]=useState(f.process_key??'');
 const [localPort,setLocalPort]=useState(f.local_port??''),[remotePort,setRemotePort]=useState(f.remote_port??'');
 const [from,setFrom]=useState(f.from??''),[to,setTo]=useState(f.to??''),[range,setRange]=useState(()=>eventRange(f));
 const [windowStart,setWindowStart]=useState(''),[windowEnd,setWindowEnd]=useState('');
 const [manifest,setManifest]=useState(''),[importing,setImporting]=useState(false);
 const [busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[detail,setDetail]=useState<Row|null>(null),[host,setHost]=useState(f.host_id??''),[kind,setKind]=useState(f.kind??''),[query,setQuery]=useState(f.q??''),[filter,setFilter]=useState(f.q??''),[pagesSeen,setPagesSeen]=useState(['']),[next,setNext]=useState(''),[version,setVersion]=useState(''),[target,setTarget]=useState(''),[sending,setSending]=useState(false);
 useEffect(()=>{if(page===2)saveView(page,{host_id:host,kind,q:filter,...range})},[page,host,kind,filter,range]);
 const refreshLive=React.useCallback(()=>refresh(n=>n+1),[]);
 const live=useLiveStatus([0,1,8].includes(page)&&Boolean(username||token),username?'':token,refreshLive);
 const cursor = pagesSeen.at(-1) ?? '';
 async function api(path:string,init:RequestInit={}){const r=await fetch('/api/v1/'+path,{...init,headers:{...(token&&!username?{Authorization:`Bearer ${token}`} : {}),'Content-Type':'application/json',...init.headers}});if(r.status===403)throw new Error('当前角色无权执行此操作');if(r.status===401)throw new Error('请重新登录或检查访问令牌');if(!r.ok){const body=await r.text();throw new Error(`请求失败 (${r.status})：${body||'请检查服务和管理员令牌'}`);}return r.json();}
 useEffect(()=>{setHosts([]);setEvents([]);setStats({});setReleases([]);setUpgrades([]);setDetail(null);setNext('');setPagesSeen(['']);setNotice('');},[token]);
 useEffect(()=>{if(!username&&!token){setBusy(false);setError('');return;}let active=true;setBusy(true);setError('');setEvents([]);setNext('');Promise.allSettled([api('hosts'),api('stats'),api('events?'+new URLSearchParams({host_id:host,kind,q:filter,limit:'100',before:cursor,...range})),api('releases'),api('upgrades')]).then(results=>{if(!active)return; const [h,s,e,r,u]=results; if(h.status==='fulfilled')setHosts((h.value.items||[]).map((v:Row)=>({...v,status:typeof v.online==='boolean'?(v.online?'在线':'离线'):v.status})));if(s.status==='fulfilled')setStats(s.value);if(e.status==='fulfilled'){setEvents(e.value.items||[]);setNext(e.value.next_cursor||'')}if(r.status==='fulfilled')setReleases(r.value.items||[]);if(u.status==='fulfilled')setUpgrades(u.value.items||[]);setError(results.map((r,i)=>r.status==='rejected'?['主机','统计','事件','发布','升级'][i]+'：'+r.reason.message:'').filter(Boolean).join('；'));setBusy(false);});return()=>{active=false};},[token,revision,host,kind,filter,cursor,range]);
 const previewStatus=(host:Row)=>{const active=(host.capabilities as Row | undefined)?.http_preview_active;return active===true?'已启用':active===false?'未运行':'未知'};
 const empty=(text:string)=><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={busy ? "正在读取数据…" : text}/>;
 const table = (rows: Row[], columns: [string, string][], inspect = false, project: (row: Row) => Row = row => row) => (
  <Table className="data-table" size="small" pagination={false}
    dataSource={rows.map((row, index) => ({ row, display: project(row), key: JSON.stringify([row.host_id, row.id ?? index]) }))}
    columns={[
      ...columns.map(([key, title]) => ({
        title, key,
        render: (_: unknown, item: {display: Row}) => {
          const value = item.display[key];
          if (key.includes('_at') || key === 'last_seen'||key==='not_before') return date(value);
          return value != null && typeof value === 'object' ? JSON.stringify(value) : String(value ?? '—');
        },
      })),
      ...(inspect ? [{ title: '详情', key: 'inspect', render: (_: unknown, item: {row: Row}) =>
        <Button type="link" size="small" onClick={() => setDetail(item.row)}>JSON</Button> }] : []),
    ]}
  />
 );

 return <>
 <ConsoleLayout page={page} onNavigate={setPage} onRefresh={()=>refresh(value=>value+1)}
  refreshing={busy} role={role} authenticated={Boolean(username)} accountControls={accountControls}>
 {live&&<p className="network-note" role="status">{live}</p>}
 {!username&&<><details className="auth" open={!token || undefined}><summary>连接与访问凭据 <span>{token?'已配置令牌':'未配置令牌'}</span></summary><Form onFinish={()=>{sessionStorage.setItem('netmonitor-token',draft);setToken(draft)}}><label className="field-text">管理员令牌<Input.Password value={draft} onChange={e=>setDraft(e.target.value)} autoComplete="off" placeholder="Bearer token"/></label><Button type="primary" htmlType="submit">保存并连接</Button><Button onClick={()=>{sessionStorage.removeItem('netmonitor-token');setToken('');setDraft('')}}>清除</Button></Form><p>令牌仅保存在当前标签页的会话存储中。演示环境请勿直接暴露到公网；当前使用单一管理员凭据，持有者可管理所有主机与升级。生产部署需配置 HTTPS 和访问控制。</p></details>{!token&&<Alert className="feedback" type="info" title="请先配置管理员令牌"/>}</>}{error&&<Alert className="feedback" type="error" showIcon title={error}/>}{notice&&<Alert className="feedback" type="success" showIcon title={notice}/>}
 {!canOpen(page,role,Boolean(username))&&<Alert type="warning" title="页面不存在或当前账号无权访问"/>}
 {page===0&&<><section className="metrics">{[['已登记主机',stats.hosts,'主机资产'],['已保留事件',stats.events,'持久化采集记录'],['最近事件',date(stats.last_event_at),'服务端接收时间']].map(([label,value,sub])=><article key={String(label)}><Statistic title={String(label)} value={busy ? "…" : String(value ?? "—")}/><small>{String(sub)}</small></article>)}</section><section className="panel"><div className="panel-head"><div><h2>主机状态</h2><p>已登记 Agent 的最近心跳与运行版本</p></div><Button onClick={()=>setPage(1)}>全部主机</Button></div>{table(hosts.slice(0,6),[['host_id','主机标识'],['status','状态'],['version','Agent 版本'],['last_seen','最近上报']])}</section></>}
 {page===1&&<section className="panel"><div className="panel-head"><div><h2>主机资产清单</h2><p>HTTP 数量为本次 Agent 运行累计解析数，包含入队前统计。状态取自最近心跳。时差为 Agent 发送时间减服务端接收时间，包含网络延迟。</p></div><span className="badge">{hosts.length} 台主机</span></div>{table(hosts,[['host_id','主机标识'],['status','状态'],['os','系统'],['arch','架构'],['kernel','内核'],['version','版本'],['clock_offset_ms','估算时差（ms）'],['preview','HTTP 预览'],['http_requests_seen','首请求数'],['http_responses_seen','首响应数'],['tcp_state_lost_samples','TCP 状态丢失'],['tcp_accept_lost_samples','TCP 接收丢失'],['udp_capture_socket_drops','UDP 采集队列丢包'],['udp_flow_overflow_datagrams','UDP 汇总超限（数据报）'],['queued_events','待上传事件'],['queue_bytes','队列占用（B）'],['queue_limit_bytes','队列上限（B）'],['dropped_queue_events','队列丢弃'],['last_seen','最近上报']],true,host=>({...host,preview:previewStatus(host),...Object.fromEntries(['http_requests_seen','http_responses_seen','tcp_state_lost_samples','tcp_accept_lost_samples','udp_capture_socket_drops','udp_flow_overflow_datagrams','queued_events','queue_bytes','queue_limit_bytes','dropped_queue_events'].map(key=>[key,(host.capabilities as Record<string, unknown> | undefined)?.[key]]))}))}</section>}
 {page===2&&<section className="panel event-panel"><div className="panel-head"><div><h2>采集事件</h2><p>筛选主机和事件类型，检查原始载荷</p></div></div><Form className="event-filters compact-event-filters" onFinish={()=>{if ([localPort, remotePort].some(port => port && (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535))) {
    setError('端口须为 1 至 65535 的整数'); return;
  }
  if (processKey && !/^[0-9a-fA-F]{64}$/.test(processKey)) {
    setError('进程标识须为 64 位十六进制字符'); return;
  }
  const start=from ? new Date(from) : null;const end=to ? new Date(to) : null;if ((start && !Number.isFinite(start.getTime())) || (end && !Number.isFinite(end.getTime())) || (start && end && start >= end)) {setError('请输入有效的时间范围，结束时间须晚于开始时间');return;}setPagesSeen(['']);setFilter(query);setRange({from:start?.toISOString() ?? '',to:end?.toISOString() ?? '',local_port:localPort,remote_port:remotePort,dns_domain:kind.trim()==="dns_packet"?dnsDomain.trim():"",dns_phase:kind.trim()==="dns_packet"?dnsPhase:"",process_key:processKey.trim(),http_status:kind==='http_response'?httpStatus:'',udp_direction:kind==="udp_flow"?udpDirection:""})}}><div className="event-filter-grid"><label className="field-select">主机<Select aria-label="主机" showSearch={{optionFilterProp: "label"}} value={host} onChange={value => {setPagesSeen(['']);setHost(value)}}
 options={[{value: "", label: "全部主机"}, ...hosts.map(h => ({value: String(h.host_id), label: String(h.host_id)}))]}/></label><label className="field-select">事件类型<Select aria-label="事件类型" value={kind} onChange={value => {setPagesSeen(['']);setKind(value);setHTTPStatus('');setRange(current=>({...current,http_status:'',dns_domain:'',dns_phase:'',udp_direction:''}))}}
 options={[{value: "", label: "全部类型"}, {value: "http_request", label: "HTTP 首请求"}, {value: "http_response", label: "HTTP 首响应"}, {value: "dns_packet", label: "DNS 报文"}, {value: "connection_summary", label: "TCP 连接摘要"}, {value: "tcp_state", label: "TCP 状态变化"}, {value: "tcp_accept", label: "TCP 入站接收"}, {value: "tcp_snapshot", label: "TCP 快照"}, {value: "udp_snapshot", label: "UDP 快照"}, {value: "udp_flow", label: "UDP 通信汇总"}]}/></label><label className="field-text">关键词<Input value={query} onChange={e=>setQuery(e.target.value)} placeholder="域名、地址或进程"/></label><div className="event-filter-actions"><Button type="primary" htmlType="submit">检索</Button></div></div><Collapse ghost size="small" items={[{key: "advanced", label: "高级筛选", children: <><div className="event-filter-grid event-filter-range"><label className="field-text">进程标识<Input value={processKey} onChange={e=>setProcessKey(e.target.value)} pattern="[0-9a-fA-F]{64}" maxLength={64} placeholder="64 位十六进制标识"/></label><label className="field-time">开始时间（本地）<LocalDateTime value={from} onChange={setFrom}/></label><label className="field-time">结束时间（不含）<LocalDateTime value={to} onChange={setTo}/></label><label className="field-port">本地端口<Input type="number" min={1} max={65535} value={localPort} onChange={e=>setLocalPort(e.target.value)}/></label><label className="field-port">对端端口<Input type="number" min={1} max={65535} value={remotePort} onChange={e=>setRemotePort(e.target.value)}/></label></div>{kind==="http_response"&&<div className="event-filter-grid"><label className="field-port">HTTP 状态码<Input type="number" min={100} max={599} step={1} placeholder="100–599" value={httpStatus} onChange={e=>setHTTPStatus(e.target.value)}/></label></div>}{kind==="dns_packet"&&<div className="event-filter-grid event-filter-dns"><label className="field-text">DNS 域名<Input value={dnsDomain} maxLength={254} onChange={e=>setDNSDomain(e.target.value)} placeholder="例如 baidu.com"/></label><label className="field-compact">DNS 报文<Select aria-label="DNS 报文" value={dnsPhase} onChange={value => setDNSPhase(value)}
 options={[{value: "", label: "全部"}, {value: "query", label: "查询"}, {value: "response", label: "应答"}]}/></label></div>}{kind==="udp_flow"&&<div className="event-filter-grid"><label className="field-compact">UDP 方向<Select aria-label="UDP 方向" value={udpDirection} onChange={value => setUDPDirection(value)}
 options={[{value: "", label: "全部方向"}, {value: "out", label: "发送"}, {value: "in", label: "接收"}]}/></label></div>}</>}]} /></Form>{events.length>0 && !busy && (!username || role==='admin' || role==='analyst') && <Button onClick={async()=>{
 try {
 const data=await api('events?'+new URLSearchParams({host_id:host,kind,q:filter,limit:'100',before:cursor,...range,export:'json'}));
 const link=document.createElement('a');
 link.href=URL.createObjectURL(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}));
 link.download='events.json';
 link.click();
 setTimeout(()=>URL.revokeObjectURL(link.href),1000);
 } catch(e){setError((e as Error).message)}
}}>按当前条件导出本页 JSON</Button>}{events.length ? <EventTable rows={events} onInspect={setDetail}/> : empty('暂无数据')}<Pagination page={pagesSeen.length} busy={busy} next={next}
  onFirst={()=>setPagesSeen([''])}
  onPrevious={()=>setPagesSeen(current=>current.slice(0,-1))}
  onNext={()=>setPagesSeen(current=>[...current,next])}/></section>}
 {page===10&&<HTTPAnalysis hosts={hosts} request={api} revision={revision} credential={username||token}/>} {page===11&&canOpen(page,role,Boolean(username))&&<AgentConfig hosts={hosts} request={api}/>}
 {page===9&&canOpen(page,role,Boolean(username))&&<UsersPage/>}{page===8&&<Interfaces hosts={hosts}/>}{page>=4&&page<=7&&<NetworkView key={page} mode={page===4?"connections":page===5?"services":page===6?"trends":"udp"} hosts={hosts} revision={revision} credential={username||token} request={api}/>}{page===3&&canOpen(page,role,Boolean(username))&&<><section className="panel"><div className="panel-head"><div><h2>导入发布清单</h2><p>粘贴签名发布清单 JSON，或选择本地文件。服务端将验证清单。</p></div></div><Form className="filters release-form" onFinish={async ()=>{setImporting(true);setError('');try{const data=JSON.parse(manifest);if(!data||Array.isArray(data)||typeof data!=='object')throw new Error('清单必须是 JSON 对象');await api('releases',{method:'POST',body:JSON.stringify(data)});setNotice('发布清单已导入。');setManifest('');refresh(x=>x+1)}catch(e){setError((e as Error).message)}finally{setImporting(false)}}}><label className="manifest">发布清单<Input.TextArea required rows={7} value={manifest} onChange={e=>setManifest(e.target.value)} placeholder='{"version":"1.0.0", ...}'/></label><Upload accept=".json,application/json" showUploadList={false} beforeUpload={async file => {
    try { setManifest(await file.text()); } catch { setError('无法读取所选文件'); }
    return Upload.LIST_IGNORE;
  }}><Button>选择 JSON 文件</Button></Upload><Button type="primary" htmlType="submit" disabled={importing||!manifest.trim()}>{importing?'导入中…':'导入发布'}</Button></Form></section><section className="panel"><div className="panel-head"><div><h2>下发升级任务</h2><p>时间留空时立即开放，默认有效期 24 小时。离线主机等待心跳，已开始切换的任务可在窗口结束后继续验证。</p></div></div><Form className="filters" onFinish={async ()=>{setSending(true);setError('');setNotice('');try{await api('upgrades',{method:'POST',body:JSON.stringify({host_id:target,version,not_before:windowStart?new Date(windowStart).toISOString():undefined,expires_at:windowEnd?new Date(windowEnd).toISOString():undefined})});setNotice('升级任务已提交，请刷新查看执行结果。');refresh(x=>x+1)}catch(e){setError((e as Error).message)}finally{setSending(false)}}}><label className="field-select">目标主机<Select aria-label="目标主机" showSearch={{optionFilterProp: "label"}} value={target} onChange={value => setTarget(value)}
 options={[{value: "", label: "请选择主机"}, ...hosts.map(h => ({value: String(h.host_id), label: String(h.host_id)}))]}/></label><label className="field-select">发布版本<Select aria-label="发布版本" value={version} onChange={value => setVersion(value)}
 options={[{value: "", label: "请选择版本"}, ...[...new Set(releases.map(r=>String(r.version)))].map(v => ({value: v, label: v}))]}/></label><label className="field-time">允许开始<LocalDateTime value={windowStart} onChange={setWindowStart}/></label><label className="field-time">截止时间<LocalDateTime value={windowEnd} onChange={setWindowEnd}/></label><Button type="primary" htmlType="submit" disabled={sending||!target||!version}>{sending?'提交中…':'提交升级'}</Button></Form></section><section className="panel"><div className="panel-head"><h2>升级记录</h2></div>{table(upgrades.map(u=>({...u,availability:u.online===true?'在线':u.online===false?'离线':'未知'})),[['host_id','主机'],['availability','心跳'],['version','目标版本'],['not_before','允许开始'],['expires_at','截止时间'],['status','状态'],['state_version','状态版本'],['message','执行信息'],['updated_at','更新时间']])}</section><section className="panel"><div className="panel-head"><h2>可用发布</h2></div>{table(releases,[['version','版本'],['os','系统'],['arch','架构'],['kernels','允许内核'],['sha256','SHA-256']],true)}</section></>}
 </ConsoleLayout>
 <Modal title={page===1?"主机能力与状态":"原始数据"} open={detail !== null} footer={null} width={860} onCancel={() => setDetail(null)}>
 {detail && page===1 && <HostHealth host={detail}/>}
 {detail && page===2 && <ProcessDetail host={String(detail.host_id??"")} identity={String((detail.payload as Row)?.process_key??"")} from={range.from} to={range.to} request={api}/>}
 <JsonViewer value={detail}/>
 </Modal></>
}
createRoot(document.getElementById('root')!).render(<React.StrictMode><ConfigProvider locale={zhCN} theme={{token: {colorPrimary: "#214fab", controlHeight: 44, borderRadius: 6, fontFamily: "inherit"}}}><AccountGate>{(username, accountControls,role) => <RoutedApp role={role} username={username} accountControls={accountControls}/>}</AccountGate></ConfigProvider></React.StrictMode>);
