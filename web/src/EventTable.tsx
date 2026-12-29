import { Button, Table, Tag } from 'antd';
import { eventColumns } from './eventColumns';

type EventRow = Record<string, unknown>;
const display = (value: unknown) => String(value ?? '—');

import {displayTime} from './viewState';
export function EventTable({ rows, onInspect }: { rows: EventRow[]; onInspect: (row: EventRow) => void }) {
  const events = rows.map(row => ({ row, fields: eventColumns(row) }));
  return <Table className="data-table" size="small" pagination={false} dataSource={events}
    rowKey={({row}) => JSON.stringify([row.host_id, row.id])}
    columns={[
      {title: '主机', render: (_, {row}) => display(row.host_id)},
      {title: '类型', render: (_, {row}) => <Tag color={row.kind === 'dns_packet' ? 'blue' : undefined}>{display(row.kind)}</Tag>},
      {title: '本地 / 来源', render: (_, {row, fields}) => display(row.kind === 'dns_packet' ? fields.dns_source : fields.local_endpoint)},
      {title: '对端 / 目的', render: (_, {row, fields}) => display(row.kind === 'dns_packet' ? fields.dns_destination : fields.remote_endpoint)},
      {title: '摘要', render: (_, {row, fields}) => {
        if (row.kind === 'http_response') {
          const ns = fields.header_duration_ns;
          const duration = typeof ns === 'number' ? (ns / 1e6).toLocaleString('zh-CN', {maximumFractionDigits: 3}) + ' ms' : '—';
          return [display(fields.http_method), display(fields.http_host), 'HTTP ' + display(fields.status), '请求头至响应头 ' + duration, 'ID ' + display(fields.request_id)].join(' · ');
        }
        if (row.kind === 'http_request') return [display(fields.http_method), display(fields.http_host), 'ID ' + display(fields.request_id)].join(' · ');
        if (row.kind === 'dns_packet') return [fields.dns_detail, fields.dns_transaction == null ? '' : 'DNS ID ' + fields.dns_transaction].filter(Boolean).join(' · ') || '—';
        if (row.kind === 'udp_flow') return [fields.udp_direction, display(fields.udp_datagrams) + ' 个数据报', display(fields.udp_bytes) + ' B', fields.udp_owners].filter(Boolean).join(' · ');
        const payload = row.payload as Record<string, unknown> | undefined;
        const transition = payload?.old_state && payload.new_state ? display(payload.old_state) + ' → ' + display(payload.new_state) : '';
        return [transition, fields.associated_process].filter(Boolean).join(' · ') || '—';
      }},
      {title: '接收时间', render: (_, {row}) => row.received_at ? displayTime(row.received_at) : '—'},
      {title: '详情', width: 76, render: (_, {row}) => <Button type="link" size="small" onClick={() => onInspect(row)}>JSON</Button>},
    ]}
  />;
}
