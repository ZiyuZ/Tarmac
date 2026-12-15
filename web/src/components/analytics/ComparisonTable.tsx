import { useI18n } from '../../i18n';
import { cn } from '../../lib/utils';
import type { BatchMetricsSummaryRow as Job } from '../../types';
import { formatMetric } from '../../utils';
import { JobStatusBadge } from '../StatusBadge';
import { Button } from '../ui/button';
import { Hint } from '../ui/tooltip';
import { Table, MetricTableBody, TableCell, TableHead, TableHeader, TableRow } from '../ui/table';
import { sampleTitle, type ComparisonColumn, type ConfigColumn } from './comparison';
import type { Goal } from './metrics';

interface Props {
  rows: Job[];
  fields: (ComparisonColumn | ConfigColumn)[];
  decimals: number;
  transposed: boolean;
  sortCol: string;
  sortAsc: boolean;
  onSort: (id: string, goal?: Goal | null) => void;
  onSelectJob: (id: string) => void;
}

type Field = 'status' | 'node' | ComparisonColumn | ConfigColumn;

function fieldId(field: Field | 'job_name') {
  return typeof field === 'string' ? field : 'value' in field ? field.name : field.id;
}

export function ComparisonTable({
  rows,
  fields,
  decimals,
  transposed,
  sortCol,
  sortAsc,
  onSort,
  onSelectJob,
}: Props) {
  const { t } = useI18n();
  const items: Field[] = ['status', 'node', ...fields];
  const labels = {
    job_name: t.batches.colJob,
    status: t.batches.colStatus,
    node: t.batches.colNode,
  };

  function heading(field: Field | 'job_name') {
    const config = typeof field !== 'string' && 'value' in field;
    const id = fieldId(field);
    const label =
      typeof field === 'string'
        ? labels[field]
        : config && field.label
          ? t.metrics[field.label]
          : field.name;
    const goal = typeof field !== 'string' && 'goal' in field ? field.goal : null;
    const active = id === sortCol;
    const left = field === 'job_name' || transposed;
    const row = transposed && field !== 'job_name';
    return (
      <TableHead
        key={id}
        scope={row ? 'row' : 'col'}
        aria-sort={active ? (sortAsc ? 'ascending' : 'descending') : undefined}
        className={cn(
          'p-0',
          left && 'sticky left-0 z-10 w-px border-r border-[var(--border-hairline)]',
          left && (row ? 'bg-[var(--bg-surface)]' : 'bg-[var(--bg-subtle)]'),
          active && 'text-[var(--accent)]',
        )}
      >
        {config ? (
          <div className="w-max max-w-[min(14rem,32vw)] px-3 py-2 [overflow-wrap:anywhere]">
            {label}
          </div>
        ) : (
          <Hint text={goal ? (goal === 'min' ? t.metrics.lower : t.metrics.higher) : undefined}>
            <button
              type="button"
              className={cn(
                'w-full cursor-pointer px-3 py-2 hover:text-[var(--text-primary)]',
                row
                  ? 'w-max max-w-[min(14rem,32vw)] text-left [overflow-wrap:anywhere]'
                  : 'whitespace-nowrap',
                typeof field !== 'string' && !row ? 'text-right' : 'text-left',
              )}
              onClick={() => onSort(id, goal)}
            >
              {label}
              {active && (sortAsc ? ' ↑' : ' ↓')}
            </button>
          </Hint>
        )}
      </TableHead>
    );
  }

  function jobHeading(job: Job) {
    return (
      <TableHead
        key={job.job_id}
        scope={transposed ? 'col' : 'row'}
        className={cn(
          'px-1 py-1.5',
          !transposed &&
            'sticky left-0 z-10 border-r border-[var(--border-hairline)] bg-[var(--bg-surface)]',
        )}
      >
        <Button
          variant="ghost"
          size="xs"
          type="button"
          onClick={() => onSelectJob(job.job_id)}
          className={cn(
            'block truncate',
            transposed ? 'ml-auto max-w-52' : 'max-w-[min(15rem,30vw)]',
          )}
        >
          {job.job_name}
        </Button>
      </TableHead>
    );
  }

  function cell(job: Job, field: Field) {
    const key = transposed ? job.job_id : fieldId(field);
    if (field === 'status') {
      return (
        <TableCell key={key} className={transposed ? 'text-right' : undefined}>
          <JobStatusBadge status={job.status} />
        </TableCell>
      );
    }
    if (field === 'node') {
      return (
        <TableCell
          key={key}
          className={cn(
            'whitespace-nowrap font-mono text-[11px] text-[var(--text-muted)]',
            transposed && 'text-right',
          )}
        >
          {job.node || '—'}
        </TableCell>
      );
    }
    if ('value' in field) {
      return (
        <TableCell key={key}>
          <div className="max-h-36 min-w-20 max-w-72 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere]">
            {field.value(job) ?? '—'}
          </div>
        </TableCell>
      );
    }
    const sample = field.sample(job);
    const display = sample ? formatMetric(sample.value, decimals, field.key) : '—';
    const detail =
      sample &&
      (sample.epoch !== undefined || sample.step !== undefined || Number(display) !== sample.value)
        ? sampleTitle(sample)
        : undefined;
    const best = job.status === 'succeeded' && sample && sample.value === field.best;
    return (
      <TableCell
        key={key}
        aria-label={detail}
        className={cn(
          'whitespace-nowrap text-right tabular-nums',
          best ? 'font-bold text-[var(--success-text)]' : 'text-[var(--text-secondary)]',
        )}
      >
        {display}
      </TableCell>
    );
  }

  return (
    <div className="min-h-0 overflow-auto rounded-lg border border-[var(--border-hairline)]">
      <Table>
        <TableHeader className="z-20">
          <TableRow>
            {heading('job_name')}
            {transposed ? rows.map(jobHeading) : items.map(heading)}
          </TableRow>
        </TableHeader>
        <MetricTableBody>
          {transposed
            ? items.map((field) => (
                <TableRow key={fieldId(field)}>
                  {heading(field)}
                  {rows.map((job) => cell(job, field))}
                </TableRow>
              ))
            : rows.map((job) => (
                <TableRow key={job.job_id}>
                  {jobHeading(job)}
                  {items.map((field) => cell(job, field))}
                </TableRow>
              ))}
        </MetricTableBody>
      </Table>
    </div>
  );
}
