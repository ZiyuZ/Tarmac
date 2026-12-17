import type { JobProgress } from './types';

export function stageView(p?: JobProgress) {
  if (!p?.stage || p.current == null) return;
  const count = p.total ? `${p.current}/${p.total}` : String(p.current);
  const percent = p.total && p.percent != null
    ? p.current === p.total ? 100 : Math.min(99.9, Number(p.percent.toFixed(1)))
    : undefined;
  return { title: p.stage, count, description: `${p.stage} ${count}`, percent };
}
