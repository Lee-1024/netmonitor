import {Alert, Button, Form, Input, InputNumber, Select, Switch} from 'antd';
import {useEffect, useState} from 'react';

export function AgentConfig({hosts,request}:{hosts:Record<string,unknown>[];request:(path:string,init?:RequestInit)=>Promise<any>}){
 const [host,setHost]=useState('');const [cfg,setCfg]=useState<any>();const [error,setError]=useState('');const [saved,setSaved]=useState('');
 useEffect(()=>{if(!host){setCfg(undefined);return}request('agent-config?host_id='+encodeURIComponent(host)).then(setCfg).catch(e=>setError(e.message))},[host]);
 return <section className="panel"><div className="panel-head"><div><h2>Agent 采集配置</h2><p>配置持久化保存，Agent 重启后继续使用。</p></div></div>
 <Form className="filters agent-config-form" initialValues={cfg} key={host+JSON.stringify(cfg)} onFinish={async values=>{try{setError('');setSaved('');const ports=String(values.http_ports||'').split(',').map((v:string)=>v.trim()).filter(Boolean).map(Number);if(ports.some((p:number)=>!Number.isInteger(p)||p<1||p>65535))throw new Error('端口必须是 1–65535');await request('agent-config',{method:'PUT',body:JSON.stringify({version:1,http:{enabled:values.enabled,parse_ports:ports,max_connections:values.max_connections,max_header_bytes:values.max_header_bytes,timeout_seconds:values.timeout_seconds}})});setSaved('配置已保存')}catch(e){setError((e as Error).message)}}}>
 <Form.Item label="主机" required><Select value={host} onChange={setHost} options={hosts.map(h=>({label:String(h.host_id),value:String(h.host_id)}))}/></Form.Item>
 {cfg&&<><Form.Item label="HTTP 明文解析" name="enabled" valuePropName="checked"><Switch/></Form.Item><Form.Item label="解析端口" name="http_ports"><Input placeholder="留空表示所有端口，例如 80,8080"/></Form.Item><Form.Item label="最大连接数" name="max_connections"><InputNumber min={1} max={65536}/></Form.Item><Form.Item label="最大头部字节" name="max_header_bytes"><InputNumber min={1024} max={1048576}/></Form.Item><Form.Item label="超时秒数" name="timeout_seconds"><InputNumber min={1} max={60}/></Form.Item><Button type="primary" htmlType="submit">保存配置</Button></>}
 </Form>{error&&<Alert type="error" message={error}/>} {saved&&<Alert type="success" message={saved}/>}</section>
}
