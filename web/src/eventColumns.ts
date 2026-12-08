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
