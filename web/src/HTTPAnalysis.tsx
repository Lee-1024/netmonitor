import {displayTime,readView,saveView} from './viewState';
import {useEffect, useState} from 'react';
import {Alert, Button, Form, Input, message, Modal, Select, Switch, Table, Tag} from 'antd';
import {copyText} from './copyText';
import {Pagination} from './Pagination';
import {JsonViewer} from './JsonViewer';

type Item = {
  id: string; host_id: string; received_at: string; kind: string;
  payload: {request_id?: string; method?: string; host?: string; source?: string;
    destination?: string; status?: number; header_duration_ns?: number};
};
type Result = {items: Item[]; next_cursor: string};
type Props = {
  hosts: Record<string,unknown>[]; credential: string; revision: number;
  request: (path:string, init?:RequestInit)=>Promise<Result>;
};

export function HTTPAnalysis({hosts,credential,revision,request}:Props) {
  const [params,setParams]=useState(()=>({kind:'http_response',host_id:'',q:'',http_status:'',...readView(location.hash).fields}));
  useEffect(()=>saveView(10,params),[params]);
  const [pages,setPages]=useState(['']);
  const [selected,select]=useState<Item>();
  const [list,setList]=useState<Result>();
  const [pair,setPair]=useState<Result>();
  const [error,setError]=useState('');
  const [detailError,setDetailError]=useState('');
  const [autoRefresh,setAutoRefresh]=useState(false);
  useEffect(()=>{
    if(!autoRefresh)return;
    const timer=window.setInterval(()=>window.dispatchEvent(new Event('netmonitor-http-refresh')),10000);
    return ()=>window.clearInterval(timer);
  },[autoRefresh]);
  useEffect(()=>{
    const refresh=()=>setPages(p=>[...p.slice(0,1)]);
    window.addEventListener('netmonitor-http-refresh',refresh);
    return ()=>window.removeEventListener('netmonitor-http-refresh',refresh);
  },[]);
  useEffect(()=>{
    setList(undefined);setError('');
    if(!credential)return;
    const controller=new AbortController();
    const {signal}=controller;
    const query=new URLSearchParams({...params,before:pages.at(-1)!,limit:'100'});
    request('events?'+query,{signal}).then(data=>{if(!signal.aborted)setList(data)})
      .catch(e=>{if(!signal.aborted)setError(e.message)});
    return ()=>controller.abort();
  },[params,pages,credential,revision]);
  useEffect(()=>{
    setPair(undefined);setDetailError('');
    if(!selected?.payload.request_id||!credential)return;
    const controller=new AbortController();
    const {signal}=controller;
    const query=new URLSearchParams({host_id:selected.host_id,request_id:selected.payload.request_id,limit:'10'});
    request('events?'+query,{signal}).then(data=>{if(!signal.aborted)setPair(data)})
      .catch(e=>{if(!signal.aborted)setDetailError(e.message)});
    return ()=>controller.abort();
  },[selected,credential,revision]);
  const rows=pair?.items.filter(row=>row.payload.request_id===selected?.payload.request_id);
  return <section className="panel">
    <Form className="filters http-analysis-filters" initialValues={params} onFinish={values=>{
      setPages(['']);
      setParams({...values,http_status:values.kind==='http_response'?values.http_status:''});
    }}>
      <Form.Item label="主机" name="host_id"><Select style={{minWidth:150}} options={[
        {label:'全部主机',value:''},...hosts.map(h=>({label:String(h.host_id),value:String(h.host_id)}))
      ]}/></Form.Item>
      <Form.Item label="记录" name="kind"><Select style={{minWidth:120}} options={[
        {label:'HTTP 响应',value:'http_response'},{label:'HTTP 请求',value:'http_request'}
      ]}/></Form.Item>
      <Form.Item label="关键词" name="q"><Input allowClear maxLength={200} placeholder="Host、端点或请求 ID"/></Form.Item>
      <Form.Item noStyle shouldUpdate>{({getFieldValue})=>getFieldValue('kind')==='http_response' &&
        <Form.Item label="状态码" name="http_status"><Input type="number" min={100} max={599} placeholder="100–599"/></Form.Item>}
      </Form.Item>
      <Button type="primary" htmlType="submit">检索</Button><span>自动刷新 <Switch checked={autoRefresh} onChange={setAutoRefresh}/></span>
    </Form>
    {error && <Alert type="error" message={error}/>}
    <Table<Item> className="data-table" size="small" pagination={false} scroll={{x:1050}}
      loading={!!credential&&!error&&!list} dataSource={list?.items??[]} rowKey={r=>JSON.stringify([r.host_id,r.id])}
      columns={[
        {title:'接收时间',render:(_,r)=>displayTime(r.received_at)},
        {title:'主机',dataIndex:'host_id'},
        {title:'方法',render:(_,r)=>r.payload.method??'—'},
        {title:'Host',render:(_,r)=>r.payload.host??'—'},
        {title:'来源 → 目的',render:(_,r)=>[r.payload.source,r.payload.destination].join(' → ')},
        {title:'请求 ID',render:(_,r)=>r.payload.request_id?<code className="http-id-cell">{r.payload.request_id}</code>:'—'},
        {title:'状态码',render:(_,r)=>{const code=r.payload.status;return code?<Tag color={code>=500?'red':code>=400?'orange':'blue'}>{code}</Tag>:'—'}},
        {title:'请求头至响应头',render:(_,r)=>typeof r.payload.header_duration_ns==='number'?(r.payload.header_duration_ns/1e6).toFixed(3)+' ms':'—'},
        {title:'关联记录',render:(_,r)=><Button type="link" disabled={!r.payload.request_id} onClick={()=>select(r)}>查看详情</Button>}
      ]}/>
    <Pagination page={pages.length} next={list?.next_cursor} busy={!list&&!error}
      onFirst={()=>setPages([''])} onPrevious={()=>setPages(p=>p.slice(0,-1))}
      onNext={()=>list?.next_cursor&&setPages(p=>[...p,list.next_cursor])}/>
    <Modal open={!!selected} title="HTTP 请求与响应" width={820} footer={null} onCancel={()=>select(undefined)}>
      <p className="http-request-id">请求 ID　<code>{selected?.payload.request_id}</code> <Button size="small" onClick={async()=>{if(selected?.payload.request_id){const ok=await copyText(selected.payload.request_id);message[ok?'success':'error'](ok?'请求 ID 已复制':'复制失败，请手动选择文本')}}}>复制</Button></p>
      {detailError?<Alert type="error" message={detailError}/>:!rows?'正在读取…':
        <>
        {rows.some(r=>r.kind==='http_request') && rows.some(r=>r.kind==='http_response') && (()=>{
          const response=rows.find(r=>r.kind==='http_response');
          const code=response?.payload.status??0;
          return <Alert type={code>=500?'error':code>=400?'warning':'success'} message={code?`已关联请求和响应，HTTP ${code}`:'已关联请求和响应'}/>;
        })()}
        {(!rows.some(r=>r.kind==='http_request')||!rows.some(r=>r.kind==='http_response')) && <Alert type="warning" message={!rows.some(r=>r.kind==='http_request')?'缺少请求记录':'缺少响应记录，可能是超时、截断或采集丢失'}/>} 
        {['http_request','http_response'].map(kind=>{
          const matches=rows.filter(r=>r.kind===kind);
          return <section key={kind}><h3>{kind==='http_request'?'请求':'响应'}</h3>
            {matches.length?matches.map(r=><JsonViewer key={r.id} value={r.payload}/>):
              <p>最近 24 小时内未查到关联记录，无法据此判断请求是否失败。</p>}
          </section>
        })}</>}
    </Modal>
  </section>
}
