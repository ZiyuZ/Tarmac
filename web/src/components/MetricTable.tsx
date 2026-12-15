import { Hint } from './ui/tooltip';
import { useChartPrefs } from '../hooks/useChartPrefs';
import { useMemo, useState } from 'react';
import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, ChevronsUpDown } from 'lucide-react';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import { formatMetric } from '../utils';
import { bestObservation, type MetricColumn, type Observation } from './analytics/metrics';
import { Card } from './ui/card';
import { Table, MetricTableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table';

interface Props {
  rows: Observation[];
  columns: MetricColumn[];
  axis: string;
  formatX: (x: number) => string;
  decimals: number;
  bestX?: number;
  pinned: number | null;
  onPin: (x: number) => void;
}

export function MetricTable({ rows, columns, axis, formatX, decimals, bestX, pinned, onPin }: Props) {
  const { t } = useI18n();
  const {
    prefs: { sort, metricsTransposed: transposed },
    updatePrefs,
    canEdit,
  } = useChartPrefs();
  const [hovered, setHovered] = useState(-1);
  const sortKey = columns.some((c) => c.id === sort.key) ? sort.key : '';
  const ascending = sortKey !== sort.key || sort.ascending;

  const ranked = useMemo(
    () =>
      columns.map((c) => ({
        ...c,
        best: bestObservation(rows, c.id, c.goal)?.values.get(c.id),
      })),
    [rows, columns],
  );
  const sorted = useMemo(() => {
    const direction = ascending ? 1 : -1;
    return [...rows].sort((a, b) => {
      if (!sortKey) return direction * (a.x - b.x);
      const av = a.values.get(sortKey);
      const bv = b.values.get(sortKey);
      if (av === undefined) return bv === undefined ? 0 : 1;
      if (bv === undefined) return -1;
      return direction * (av - bv);
    });
  }, [rows, sortKey, ascending]);

  // Both orientations use the same sorted observations and metric extrema.
  // Keep the grid memoized while the hovered column changes.
  const grid = useMemo(() => {
    function metricHeader(column?: MetricColumn) {
      const key = column?.id ?? '';
      const active = sortKey === key;
      const SortIcon = active ? (ascending ? ChevronUp : ChevronDown) : ChevronsUpDown;
      const GoalIcon = column?.goal === 'min' ? ArrowDown : ArrowUp;
      const goal = column?.goal
        ? column.goal === 'min'
          ? t.metrics.lower
          : t.metrics.higher
        : undefined;
      return (
        <TableHead
          key={key}
          scope={transposed && column ? 'row' : 'col'}
          aria-sort={active ? (ascending ? 'ascending' : 'descending') : undefined}
          className={cn(
            'p-0',
            transposed &&
              column &&
              'sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-surface)] font-sans',
            !key &&
              'sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-subtle)]',
          )}
        >
          <Hint text={goal}>
            <button
              type="button"
              disabled={!canEdit}
              onClick={() =>
                updatePrefs({
                  sort: { key, ascending: active ? !ascending : !column || column.goal === 'min' },
                })
              }
              className={cn(
                'flex w-full cursor-pointer items-center justify-end gap-1 px-3 py-2.5 hover:bg-[var(--bg-hover)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent)]',
                active && 'text-[var(--accent)]',
              )}
            >
              <SortIcon aria-hidden="true" className={cn('size-3.5', !active && 'opacity-50')} />
              <span
                className={
                  transposed && column
                    ? 'max-w-[min(13rem,32vw)] whitespace-normal [overflow-wrap:anywhere]'
                    : undefined
                }
              >
                {column?.name ?? axis}
              </span>
              {goal && (
                <>
                  <GoalIcon aria-hidden="true" className="size-3 text-[var(--success-text)]" />
                  <span className="sr-only">{goal}</span>
                </>
              )}
            </button>
          </Hint>
        </TableHead>
      );
    }

    function coordinateHeader({ x, detail }: Observation) {
      return (
        <TableHead
          key={x}
          scope={transposed ? 'col' : 'row'}
          className={cn(
            'py-1.5 text-right text-[var(--text-primary)]',
            !transposed &&
              'sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-surface)]',
            x === bestX && 'text-[var(--accent)]',
            transposed &&
              x === pinned &&
              'bg-[var(--accent-soft)] shadow-[inset_0_2px_var(--accent)]',
          )}
          onClick={transposed ? () => onPin(x) : undefined}
        >
          <button
            type="button"
            aria-pressed={x === pinned}
            className="w-full cursor-pointer text-right"
          >
            {x === bestX && <span className="mr-2 font-sans text-[10px]">{t.metrics.best}</span>}
            {formatX(x)}
            {detail && (
              <span className="ml-2 text-[10px] font-normal text-[var(--text-muted)]">
                {detail}
              </span>
            )}
          </button>
        </TableHead>
      );
    }

    function valueCell(row: Observation, { id, key, best }: (typeof ranked)[number]) {
      const value = row.values.get(id);
      const display = value === undefined ? '—' : formatMetric(value, decimals, key);
      const isBest = best !== undefined && best === value;
      const detail =
        value !== undefined && Number(display) !== value
          ? (isBest ? t.metrics.best + ' · ' : '') + value
          : undefined;
      return (
        <TableCell
          key={transposed ? row.x : id}
          onClick={transposed ? () => onPin(row.x) : undefined}
          aria-label={detail}
          className={cn(
            'text-right',
            transposed && 'cursor-pointer',
            transposed && row.x === bestX && 'bg-[var(--accent-soft)]',
            transposed &&
              row.x === pinned &&
              'bg-[var(--accent-soft)] shadow-[inset_1px_0_var(--accent),inset_-1px_0_var(--accent)]',
            value === undefined && 'text-[var(--text-muted)]',
          )}
        >
          {isBest ? (
            <span className="-mx-1.5 rounded bg-[var(--success-soft)] px-1.5 py-0.5 font-bold text-[var(--success-text)]">
              <span className="sr-only">{t.metrics.best} </span>
              {display}
            </span>
          ) : (
            display
          )}
        </TableCell>
      );
    }

    return {
      headers: [
        metricHeader(),
        ...(transposed ? sorted.map(coordinateHeader) : ranked.map(metricHeader)),
      ],
      body: transposed
        ? ranked.map((column) => (
            <TableRow key={column.id}>
              {metricHeader(column)}
              {sorted.map((row) => valueCell(row, column))}
            </TableRow>
          ))
        : sorted.map((row) => (
            <TableRow
              key={row.x}
              aria-selected={row.x === pinned}
              className={cn(
                'cursor-pointer',
                row.x === bestX && 'bg-[var(--accent-soft)]',
                row.x === pinned && 'outline outline-1 -outline-offset-1 outline-[var(--accent)]',
              )}
              onClick={() => onPin(row.x)}
            >
              {coordinateHeader(row)}
              {ranked.map((column) => valueCell(row, column))}
            </TableRow>
          )),
    };
  }, [
    transposed,
    sorted,
    ranked,
    sortKey,
    ascending,
    axis,
    formatX,
    decimals,
    bestX,
    pinned,
    onPin,
    t.metrics,
    canEdit,
    updatePrefs,
  ]);

  return (
    <Card
      key={transposed ? 'metrics' : 'observations'}
      className="isolate max-h-[min(60vh,32rem)] max-w-full scroll-pl-24 overflow-auto"
    >
      <Table
        className="border-separate border-spacing-0 whitespace-nowrap"
        onMouseOver={(event) =>
          setHovered(
            (event.target as Element).closest<HTMLTableCellElement>('th, td')?.cellIndex ?? -1,
          )
        }
        onMouseLeave={() => setHovered(-1)}
      >
        <colgroup>
          {Array.from({ length: grid.headers.length }, (_, i) => (
            <col key={i} className={hovered === i ? 'bg-[var(--accent-soft)]' : undefined} />
          ))}
        </colgroup>
        <TableHeader className="z-20 shadow-[0_1px_var(--border-hairline)]">
          <TableRow className="hover:bg-transparent">{grid.headers}</TableRow>
        </TableHeader>
        <MetricTableBody className="font-mono text-[11px] text-[var(--text-secondary)] [&_tr+tr>*]:border-t [&_tr+tr>*]:border-[var(--border-hairline)]">
          {grid.body}
        </MetricTableBody>
      </Table>
    </Card>
  );
}
