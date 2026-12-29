import {Alert, Button, Descriptions, Drawer, Empty, Spin, Table, Tag} from 'antd';
import {useEffect, useState} from 'react';
import {displayTime,viewHash} from './viewState';

type Row = Record<string,unknown>;
type Entry = {id:string; kind:string; received_at:string; payload:Row};
type Props = {
  host: string;
  identity: string;
  from: string;
  to: string;
  request: (path:string,init?:RequestInit)=>Promise<unknown>;
};
const valid = (v:unknown):v is string => typeof v==='string' && /^[a-f0-9]{64}$/.test(v);
const label = (p:Row) => String(p.comm || '未知名称')+' · PID '+String(p.pid ?? '—');

export function ProcessDetail({host,identity,from,to,request}:Props) {
  const [trail,setTrail]=useState<string[]>([]);
  const key=trail.at(-1);
  const [result,setResult]=useState<{items:Entry[];next_cursor:string}>();
  const [error,setError]=useState('');
  const [window,setWindow]=useState({from,to});
  useEffect(()=>{
    if(!key)return;
    const controller=new AbortController();
    const query=new URLSearchParams({host_id:host,family_key:key,...window,limit:'500'});
    request('events?'+query,{signal:controller.signal}).then(data=>{
      if(!controller.signal.aborted)setResult(data as typeof result);
    }).catch(err=>{if(!controller.signal.aborted)setError(err.message)});
    return ()=>controller.abort();
  },[host,key,window]);
  function visit(next:string[]) {
    setResult(undefined); setError(''); setTrail(next);
  }
  if(!host||!valid(identity))return null;
  const events=result?.items??[];
  const self=events.filter(e=>e.payload.process_key===key);
  const children=new Map<string,Row>();
  const parents=new Map<string,Row>();
  for(const e of events){
    const p=e.payload;
    if(p.parent_key===key && valid(p.process_key)&&!children.has(p.process_key))children.set(p.process_key,p);
    if(p.process_key===key && valid(p.parent_key))parents.set(p.parent_key,p);
  }
  const links=(rows:Map<string,Row>,parent=false)=>Array.from(rows,([id,p])=>
    <Button key={id} type="link" disabled={trail.includes(id)} title={id} onClick={()=>visit([...trail,id])}>
      {parent?'PID '+String(p.parent_pid??'—'):label(p)}
    </Button>);
  return <>
    <Button type="link" size="small" onClick={()=>{
      const end=to||new Date().toISOString();
      setWindow({from:from||new Date(Date.parse(end)-86400000).toISOString(),to:end});
      visit([identity]);
    }}>进程详情</Button>
    <Drawer open={!!key} width={650} title="进程关系与生命周期" onClose={()=>visit([])}>
      {trail.length>1&&<Button onClick={()=>visit(trail.slice(0,-1))}>返回上一级</Button>}
      <p>{host} · {displayTime(window.from)} — {displayTime(window.to)}</p>
      <code style={{overflowWrap:'anywhere'}}>{key}</code>
      {error?<Alert type="error" title={error}/>:!result?<Spin/>:<>
        {result.next_cursor&&<Alert type="warning" title="仅展示最近 500 条关联事件，请缩小时间窗"/>}
        <Descriptions column={1} items={[
          {key:'self',label:'进程',children:self.length?label(self[0].payload):'当前时间窗内无身份记录'},
          {key:'parent',label:'观测到的父进程',children:parents.size?links(parents,true):'缺少可核对的父进程键'},
          {key:'children',label:'子进程',children:children.size?links(children):'未观测到'},
        ]}/>
        <a href={viewHash(4,{host_id:host,process:key!,...window})}>查看同一时间窗的连接</a>
        <Table size="small" rowKey="id" dataSource={self} pagination={{pageSize:10}} columns={[
          {title:'接收时间',render:(_,e)=>displayTime(e.received_at)},
          {title:'事件',dataIndex:'kind'},{title:'名称',render:(_,e)=>String(e.payload.comm??'—')}
        ]}/>
      </>}
    </Drawer>
  </>;
}

export function HostHealth({host}:{host:Row}){
  const modules=(host.capabilities as Row)?.modules;
  if(!modules||typeof modules!=='object')return <Empty description="未上报模块能力"/>;
  return <Descriptions column={1} items={Object.entries(modules).map(([name,value])=>{
    const m=value as Row;
    return {key:name,label:name,children:<><Tag color={m?.status==='active'?'green':'orange'}>{String(m?.status??'未知')}</Tag>
      {[m?.impact,m?.reason].filter(v=>typeof v==='string').join(' · ')}</>};
  })}/>;
}
