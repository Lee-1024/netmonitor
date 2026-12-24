import {Alert, Button, Form, Input, InputNumber, Select, Switch, Space, Spin} from 'antd';
import {useEffect, useState} from 'react';

type HTTP = {enabled:boolean; parse_ports:number[]; max_connections:number; max_header_bytes:number; timeout_seconds:number};
type Policy = {version:number; http:HTTP};
type Props = {hosts:Record<string,unknown>[]; request:(path:string,init?:RequestInit)=>Promise<Policy>};

export function AgentConfig({hosts,request}:Props) {
 const [host,choose]=useState<string>();
 const [reload,refresh]=useState(0);
 const [cfg,setCfg]=useState<Policy>();
 const [error,fail]=useState('');
 const [saving,busy]=useState(false);
 const [saved,confirm]=useState(false);
 const target=hosts.find(h=>h.host_id===host);
 const applied=(target?.capabilities as {config_version?:number})?.config_version;
 const path='agent-config?host_id='+encodeURIComponent(host??'');
 useEffect(()=>{
   if(!host)return;
   const controller=new AbortController();
   const {signal}=controller;
   setCfg(undefined);fail('');confirm(false);
   request(path,{signal}).then(data=>{if(!signal.aborted)setCfg(data)})
     .catch(e=>{if(!signal.aborted)fail(e.message)});
   return ()=>controller.abort();
 },[host,reload]);
 async function save(values:Omit<HTTP,'parse_ports'>&{ports:string}) {
   if(!cfg||saving)return;
   fail('');confirm(false);
   const {ports,...http}=values;
   const parts=ports?.trim()?ports.split(/[,，]/).map(v=>v.trim()):[];
   const parsed=parts.map(Number);
   if(parts.some((v,i)=>!/^\d+$/.test(v)||parsed[i]<1||parsed[i]>65535)||new Set(parsed).size!==parts.length||parts.length>4096){
     fail('请填写不重复的 1–65535 整数端口，最多 4096 个');return;
   }
   if(http.max_connections*http.max_header_bytes>128*1024*1024){fail('连接数与头部字节数乘积不得超过 128 MiB');return}
   busy(true);
   try{
     const data=await request(path,{method:'PUT',body:JSON.stringify({version:cfg.version,http:{...http,parse_ports:parsed}})});
     setCfg(data);confirm(true);
   }catch(e){fail((e as Error).message)}finally{busy(false)}
 }
 return <section className="panel">
   <div className="panel-head"><div><h2>HTTP 明文解析</h2><p>按主机保存。Agent 每 30 秒拉取一次，切换时清空在途 HTTP 解析状态。</p></div></div>
   <Space direction="vertical" size="middle" style={{width:'100%',maxWidth:680,padding:16}}>
     <Space wrap>
       <Select aria-label="目标主机" placeholder="请选择主机" style={{width:220}} value={host} disabled={saving} onChange={v=>{setCfg(undefined);choose(v)}}
         options={hosts.map(h=>({label:String(h.host_id),value:String(h.host_id)}))}/>
       <Button disabled={!host||saving} onClick={()=>refresh(v=>v+1)}>重新加载配置</Button>
     </Space>
     {error&&<Alert type="error" message={error}/>}
     {host&&!cfg&&!error&&<Spin/>}
     {saved&&<Alert type="success" message="已保存到服务端，请刷新主机数据确认应用版本"/>}
     {cfg&&target&&<>
       <p>服务端 {cfg.version?'v'+cfg.version:'尚未下发'}　最近心跳 {applied==null?'未确认':'v'+applied}　{String(target.status??'')}</p>
       <Form key={host+'-'+cfg.version} layout="vertical" disabled={saving} initialValues={{...cfg.http,ports:cfg.http.parse_ports?.join(', ')??''}} onFinish={save} onValuesChange={()=>confirm(false)}>
         <Form.Item name="enabled" label="开启 HTTP/1.x 解析" valuePropName="checked"><Switch/></Form.Item>
         <Form.Item name="ports" label="仅解析以下目标端口" extra="留空解析所有端口。多个端口用逗号分隔。"><Input placeholder="80, 8080, 3000"/></Form.Item>
         <Space wrap align="start">
           {([['max_connections','最大连接数',1,65536],['max_header_bytes','头部上限（字节）',1024,1048576],['timeout_seconds','超时（秒）',1,60]] as const).map(([name,label,min,max])=>
             <Form.Item key={name} name={name} label={label} rules={[{required:true,type:'integer',min,max,message:min+'–'+max}]}>
               <InputNumber style={{width:165}} min={min} max={max} precision={0}/>
             </Form.Item>)}
         </Space>
         <div><Button type="primary" loading={saving} htmlType="submit">保存并下发</Button></div>
       </Form>
     </>}
   </Space>
 </section>
}
