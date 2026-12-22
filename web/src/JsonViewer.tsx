import {useState} from 'react';
import {Button, message, Tag} from 'antd';
import {copyText} from './copyText';

function valueLabel(value: unknown): string {
  if (value === null) return 'null';
  if (typeof value === 'string') return `"${value}"`;
  return String(value);
}

function Node({name, value, depth = 0}: {name?: string; value: unknown; depth?: number}) {
  const complex = value !== null && typeof value === 'object';
  const [open, setOpen] = useState(depth < 1);
  if (!complex) {
    const type = value === null ? 'null' : typeof value;
    return <div className="json-row" style={{paddingLeft: depth * 18}}><span className="json-key">{name}</span><span className={`json-value json-${type}`}>{valueLabel(value)}</span></div>;
  }
  const entries = Array.isArray(value) ? value.map((item, index) => [String(index), item] as const) : Object.entries(value);
  return <div className="json-node" style={{marginLeft: depth * 18}}>
    <button className="json-toggle" onClick={() => setOpen(!open)}>{open ? '▾' : '▸'} <span className="json-key">{name}</span><Tag>{Array.isArray(value) ? `数组 ${entries.length}` : `对象 ${entries.length}`}</Tag></button>
    {open && <div>{entries.map(([key, item]) => <Node key={key} name={key} value={item} depth={depth + 1}/>)}</div>}
  </div>;
}

export function JsonViewer({value}: {value: unknown}) {
  const text = JSON.stringify(value, null, 2);
  const copy = async () => { const ok = await copyText(text); message[ok ? 'success' : 'error'](ok ? 'JSON 已复制' : '复制失败，请手动选择文本'); };
  return <div className="json-viewer"><div className="json-toolbar"><span>结构化数据</span><Button size="small" onClick={copy}>复制 JSON</Button></div><Node value={value}/></div>;
}
