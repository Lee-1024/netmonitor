const eventFields = ['from','to','local_port','remote_port','dns_domain','dns_phase','udp_direction','process_key','http_status'] as const;
const networkFields = ['host_id','window_hours','process','direction','domain','outcome','from','to'] as const;
const allowed = (page:number): readonly string[] => page === 2 ? ['host_id','kind','q',...eventFields]
  : page === 10 ? ['host_id','kind','q','http_status']
  : page >= 4 && page <= 7 ? networkFields : [];

export function canOpen(page:number, role?:string, accounts=true) {
  if (!Number.isInteger(page) || page < 0 || page > 11) return false;
  if (page === 9) return accounts && role === 'admin';
  return ![3,11].includes(page) || !accounts || role === 'admin';
}

export function readView(hash:string) {
  const params = new URLSearchParams(hash.replace(/^#/,''));
  const page = Number(params.get('page'));
  const fields:Record<string,string> = {};
  for (const key of allowed(page)) {
    const value = params.get(key);
    if (!value || value.length > 512) continue;
    if (key === 'from' || key === 'to') {
      if (!Number.isFinite(Date.parse(value)) || !/(Z|[+-]\d\d:\d\d)$/.test(value)) continue;
      fields[key] = new Date(value).toISOString();
    } else fields[key] = value;
  }
  return {page,fields};
}

export function viewHash(page:number, values:Record<string,string>={}) {
  const params = new URLSearchParams({page:String(page)});
  for (const k of allowed(page)) if (values[k]) params.set(k,values[k]);
  return '#'+params;
}

export function saveView(page:number, fields:Record<string,string>) {
  history.replaceState(null,'',viewHash(page,fields));
}

export function eventRange(fields:Record<string,string>) {
  return Object.fromEntries(eventFields.map(k=>[k,fields[k]??''])) as Record<typeof eventFields[number],string>;
}

export const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
const formatter = new Intl.DateTimeFormat('zh-CN',{dateStyle:'short',timeStyle:'medium',timeZone:zone,hour12:false});
export function displayTime(value:unknown) {
  const date = new Date(String(value));
  return value && Number.isFinite(date.getTime()) ? formatter.format(date) : '—';
}
