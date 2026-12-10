type Fields = Record<string, unknown>;

function fields(value: unknown): Fields {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Fields : {};
}

function processLabel(value: unknown): string {
  const { comm, pid } = fields(value);
  const name = typeof comm === 'string' ? comm.trim() : '';
  if (typeof pid !== 'number' || !Number.isSafeInteger(pid) || pid <= 0) return name;
  return name ? `${name} (PID ${pid})` : `PID ${pid}`;
}

// 只展示事件实际携带的端点和进程证据，兼容字段缺失的历史记录。
export function eventColumns(row: Fields): Fields {
  const payload = fields(row.payload);
  if (row.kind === 'udp_flow') {
    return {
      local_endpoint: payload.outgoing === true ? payload.source : payload.destination,
      remote_endpoint: payload.outgoing === true ? payload.destination : payload.source,
      associated_process: undefined,
    };
  }
  if (row.kind === 'dns_packet') {
    const names = Array.isArray(payload.questions)
      ? payload.questions.map(question => fields(question).name).filter(name => typeof name === 'string').join('、')
      : '';
    const answers = Array.isArray(payload.answers)
      ? payload.answers.map(answer => fields(answer).value).filter(value => typeof value === 'string').join('、')
      : '';
    const direction = payload.response === true ? '应答' : payload.response === false ? '查询' : 'DNS';
    return {
      dns_source: payload.source,
      dns_destination: payload.destination,
      dns_transaction: typeof payload.id === 'number' ? String(payload.id) : undefined,
      dns_detail: [direction, names, answers, payload.response === true && typeof payload.rcode === 'number' ? `RCODE ${payload.rcode}` : ''].filter(Boolean).join(' · '),
    };
  }
  const actors = [];
  const initiator = processLabel(payload.initiator);
  const receiver = processLabel(payload.receiver);
  if (initiator) actors.push(`发起 ${initiator}`);
  if (receiver) actors.push(`接收 ${receiver}`);
  if (!actors.length && Array.isArray(payload.owners)) {
    actors.push(...new Set(payload.owners.map(processLabel).filter(Boolean)));
  }
  return {
    local_endpoint: typeof payload.local === 'string' ? payload.local : undefined,
    remote_endpoint: typeof payload.remote === 'string' ? payload.remote : undefined,
    associated_process: actors.join('、') || processLabel(payload) || undefined,
  };
}
