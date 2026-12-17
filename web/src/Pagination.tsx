import { Button } from 'antd';
import type {MouseEvent} from 'react';

type Props = {
  page: number;
  busy?: boolean;
  next?: string;
  onFirst: () => void;
  onPrevious: () => void;
  onNext: () => void;
};

export function Pagination({page, busy, next, onFirst, onPrevious, onNext}: Props) {
  function turn(event: MouseEvent<HTMLElement>, change: () => void) {
    event.currentTarget.closest('section')?.scrollIntoView({block: 'start'});
    change();
  }
  return <div className="pagination" role="group" aria-label="结果分页">
    <Button disabled={busy || page === 1} onClick={event => turn(event, onFirst)}>首页</Button>
    <Button disabled={busy || page === 1} onClick={event => turn(event, onPrevious)}>上一页</Button>
    <span aria-live="polite">第 {page} 页</span>
    <Button disabled={busy || !next} onClick={event => turn(event, onNext)}>下一页</Button>
  </div>;
}
