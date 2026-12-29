import {useEffect,useState} from 'react';

// fetch 支持账号 Cookie 和旧版 Bearer 令牌，令牌不进入 URL。
export function useLiveStatus(enabled:boolean,token:string,onRefresh:()=>void) {
  const [status,setStatus]=useState('');
  useEffect(()=>{
    if(!enabled){setStatus('');return}
    const controller=new AbortController();
    const {signal}=controller;
    let timer:number|undefined;
    let delay=1000;
    async function connect(){
      try{
        const response=await fetch('/api/v1/live',{signal,headers:token?{Authorization:'Bearer '+token}:{}});
        if(response.status===401||response.status===403){
          if(!signal.aborted)setStatus(response.status===401?'实时连接需要重新登录':'无权订阅实时状态');
          return;
        }
        if(!response.ok||!response.body||!response.headers.get('content-type')?.startsWith('text/event-stream'))throw Error();
        const reader=response.body.pipeThrough(new TextDecoderStream()).getReader();
        let buffer='';
        while(!signal.aborted){
          const {value,done}=await reader.read();
          if(done||signal.aborted)break;
          buffer+=value;
          const frames=buffer.split(/\r?\n\r?\n/);
          buffer=frames.pop()??'';
          if(buffer.length>4096){await reader.cancel();break}
          if(frames.some(frame=>frame.startsWith('data:'))){
            delay=1000;
            setStatus('主机实时状态已连接');
            onRefresh();
          }
        }
      }catch{ /* 断线后重试，首次通知触发全量同步。 */ }
      if(!signal.aborted){
        setStatus('实时连接中断，正在重试');
        timer=window.setTimeout(connect,delay);
        delay=Math.min(delay*2,30000);
      }
    }
    setStatus('正在连接实时状态');
    void connect();
    return ()=>{controller.abort();window.clearTimeout(timer)};
  },[enabled,token,onRefresh]);
  return status;
}
