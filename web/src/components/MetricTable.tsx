import { useMemo, useState } from 'react';
import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, ChevronsUpDown } from 'lucide-react';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { JobMetric } from '../types';
import { formatMetric } from '../utils';
import { isMinimizeMetric } from './analytics/metrics';
import { Card } from './ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table';

interface MetricTableProps {
  rows: JobMetric[];
  keys: string[];
  axis: string;
  decimals: number;
}

// Metric names are user-defined and may themselves be "phase" or "step".
const AXIS = Symbol('axis');
const PHASE = Symbol('phase');
type Column = typeof AXIS | typeof PHASE | string;
const defaultSort: { key: Column; ascending: boolean } = { key: AXIS, ascending: false };

function phase(row: JobMetric) {
  return row.phase || 'train';
}

export function MetricTable({ rows, keys, axis, decimals }: MetricTableProps) {
  const { t } = useI18n();
  const [sort, setSort] = useState(defaultSort);
  const [hovered, setHovered] = useState(-1);
  const showPhase = useMemo(() => rows.some((row) => phase(row) !== phase(rows[0])), [rows]);
  const visible = sort.key === AXIS || (sort.key === PHASE ? showPhase : keys.includes(sort.key));
  const { key: sortKey, ascending } = visible ? sort : defaultSort;

  const columns = useMemo(
    () => keys.map((key) => {
      const minimize = isMinimizeMetric(key);
      let best = minimize ? Infinity : -Infinity;
      for (const row of rows) {
        const value = row.metrics?.[key];
        if (Number.isFinite(value) && (minimize ? value < best : value > best)) best = value;
      }
      return { key, minimize, best };
    }),
    [keys, rows],
  );

  // Keep row numbers independent of sorting and avoid rebuilding cells on hover.
  const body = useMemo(() => {
    const sorted = rows.map((row, index) => ({ row, step: row.step ?? index + 1 }));
    const direction = ascending ? 1 : -1;
    sorted.sort((a, b) => {
      if (sortKey === AXIS) return direction * (a.step - b.step);
      if (sortKey === PHASE) {
        return direction * phase(a.row).localeCompare(phase(b.row));
      }
      const av = a.row.metrics?.[sortKey];
      const bv = b.row.metrics?.[sortKey];
      // Missing observations always follow measured values.
      if (!Number.isFinite(av)) return Number.isFinite(bv) ? 1 : 0;
      if (!Number.isFinite(bv)) return -1;
      return direction * (av - bv);
    });

    return sorted.map(({ row, step }) => (
      <TableRow key={row.id} className="group">
        <TableHead
          scope="row"
          className="sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-surface)] py-1.5 text-right text-[var(--text-primary)] group-hover:bg-[var(--bg-hover)]"
        >
          {step}
        </TableHead>
        {showPhase && (
          <TableCell className="text-left">
            <span className="block max-w-40 truncate font-sans" title={phase(row)}>
              {phase(row)}
            </span>
          </TableCell>
        )}
        {columns.map(({ key, best }) => {
          const value = row.metrics?.[key];
          const valid = Number.isFinite(value);
          const isBest = valid && value === best;
          const formatted = valid ? formatMetric(value, decimals) : '—';
          return (
            <TableCell key={key} className={cn('text-right', !valid && 'text-[var(--text-muted)]')}>
              {isBest ? (
                <span
                  className="-mx-1.5 rounded bg-[var(--success-soft)] px-1.5 py-0.5 font-bold text-[var(--success-text)]"
                  title={t.metrics.best}
                >
                  <span className="sr-only">{t.metrics.best} </span>
                  {formatted}
                </span>
              ) : formatted}
            </TableCell>
          );
        })}
      </TableRow>
    ));
  }, [rows, columns, showPhase, sortKey, ascending, decimals, t.metrics.best]);

  function header(key: Column, label: string, minimize?: boolean) {
    const active = key === sortKey;
    const defaultAscending = minimize ?? (key === PHASE);
    const SortIcon = active ? (ascending ? ChevronUp : ChevronDown) : ChevronsUpDown;
    const GoalIcon = minimize ? ArrowDown : ArrowUp;
    const goal = minimize === undefined ? undefined : minimize ? t.metrics.lower : t.metrics.higher;
    return (
      <TableHead
        key={typeof key === 'string' ? key : undefined}
        scope="col"
        aria-sort={active ? (ascending ? 'ascending' : 'descending') : undefined}
        className={cn(
          'p-0',
          key === AXIS && 'sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-subtle)]',
        )}
      >
        <button
          type="button"
          title={goal}
          onClick={() => setSort({ key, ascending: active ? !ascending : defaultAscending })}
          className={cn(
            'flex w-full cursor-pointer items-center gap-1 px-3 py-2.5 hover:bg-[var(--bg-hover)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent)]',
            key !== PHASE && 'justify-end',
            goal && 'font-mono',
            active && 'text-[var(--accent)]',
          )}
        >
          <SortIcon aria-hidden="true" className={cn('size-3.5', !active && 'opacity-50')} />
          {label}
          {goal && (
            <>
              <GoalIcon aria-hidden="true" className="size-3 text-[var(--success-text)]" />
              <span className="sr-only">{goal}</span>
            </>
          )}
        </button>
      </TableHead>
    );
  }

  return (
    <Card className="isolate max-h-[min(60vh,32rem)] max-w-full scroll-pl-24 overflow-auto">
      <Table
        className="border-separate border-spacing-0 whitespace-nowrap"
        onMouseOver={(event) => {
          const cell = (event.target as Element).closest<HTMLTableCellElement>('th, td');
          setHovered(cell?.cellIndex ?? -1);
        }}
        onMouseLeave={() => setHovered(-1)}
      >
        <colgroup>
          {Array.from({ length: 1 + Number(showPhase) + keys.length }, (_, i) => (
            <col key={i} className={hovered === i ? 'bg-[var(--accent-soft)]' : undefined} />
          ))}
        </colgroup>
        <TableHeader className="z-20 shadow-[0_1px_var(--border-hairline)]">
          <TableRow className="hover:bg-transparent">
            {header(AXIS, axis)}
            {showPhase && header(PHASE, t.metrics.phase)}
            {columns.map(({ key, minimize }) => header(key, key, minimize))}
          </TableRow>
        </TableHeader>
        <TableBody
          className={cn(
            'font-mono text-[11px] text-[var(--text-secondary)] [&_tr+tr>*]:border-t [&_tr+tr>*]:border-[var(--border-hairline)]',
            hovered === 0 && '[&_th]:bg-[var(--bg-hover)]',
          )}
        >
          {body}
        </TableBody>
      </Table>
    </Card>
  );
}
