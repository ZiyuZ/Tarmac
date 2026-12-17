import { useEffect, useMemo, useState } from 'react';
import { ChevronDown, ChevronUp, HardDrive, LoaderCircle, RefreshCw, ScanLine, TriangleAlert } from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import { formatStorage, scanOptions, storageIssue, storageSummary, type StorageSection } from '../../storage';
import type { Node, StorageSnapshot } from '../../types';
import { Alert } from '../ui/alert';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { errMessage } from '../ui/feedback';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { StorageDetails } from './StorageDetails';

export function StorageOverview({
  node,
  onOpenJob,
  defaultExpanded = false,
}: {
  node?: Node;
  onOpenJob?: (jobId: string) => void;
  defaultExpanded?: boolean;
}) {
  const [expanded, setExpanded] = useState(defaultExpanded);
  const [controller, setController] = useState(false);
  return (
    <StorageTarget key={controller ? 'controller' : 'node'} node={controller ? undefined : node}
      expanded={expanded} toggle={() => setExpanded(!expanded)}
      nodeID={node?.id} selectController={setController} onOpenJob={onOpenJob} />
  );
}

interface TargetProps {
  node?: Node;
  nodeID?: string;
  expanded: boolean;
  toggle: () => void;
  selectController: (value: boolean) => void;
  onOpenJob?: (jobId: string) => void;
}

// Only the selected location's last measurement is read on mount. Expanding
// the card and changing resource tabs never start a filesystem scan.
function StorageTarget({ node, nodeID, expanded, toggle, selectController, onOpenJob }: TargetProps) {
  const [snapshot, setSnapshot] = useState<StorageSnapshot | null>();
  const { t, lang } = useI18n();
  const s = t.storage;
  const { available, external } = scanOptions(node);
  const [includeExternal, setIncludeExternal] = useState(false);
  const [scan, setScan] = useState<AbortController>();
  const [failure, setFailure] = useState('');
  const [section, setSection] = useState<StorageSection>('jobs');
  const summary = useMemo(() => snapshot && storageSummary(snapshot), [snapshot]);
  useEffect(() => () => scan?.abort(), [scan]);

  const id = node?.id ?? '';
  useEffect(() => {
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.storageSnapshots(signal, { node: id }).then(({ snapshots }) => {
      if (!controller.signal.aborted) setSnapshot(snapshots.find(item => item.node === id) ?? null);
    }).catch(error => {
      if (!controller.signal.aborted) {
        setSnapshot(null);
        setFailure(errMessage(error));
      }
    });
    return () => controller.abort();
  }, [id]);

  async function toggleScan() {
    if (scan) {
      scan.abort();
      setIncludeExternal(false);
      setScan(undefined);
      return;
    }
    if (!available) return;
    const controller = new AbortController();
    setScan(controller);
    setFailure('');
    try {
      const result = await api.scanStorage(node?.id ?? '', external && expanded && includeExternal, controller.signal);
      if (!controller.signal.aborted) setSnapshot(result);
    } catch (error) {
      if (!controller.signal.aborted) setFailure(errMessage(error));
    } finally {
      if (!controller.signal.aborted) {
        setScan(undefined);
        setIncludeExternal(false);
      }
    }
  }

  const stamp = snapshot?.scanned_at
    ? new Date(snapshot.scanned_at * 1000).toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' })
    : undefined;
  const Icon = scan ? LoaderCircle : snapshot ? RefreshCw : ScanLine;
  const Chevron = expanded ? ChevronUp : ChevronDown;
  return (
    <Card className="space-y-3 px-3 py-2.5" aria-label={s.title}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
            <span className="inline-flex items-center gap-1.5 text-xs text-[var(--text-secondary)]">
              <HardDrive className="size-3.5" />{node ? s.managed : s.controller}
            </span>
            {summary && <strong className="text-sm font-semibold tabular-nums">{formatStorage(summary.total)}</strong>}
            {!!summary?.issues.length && !expanded && <TriangleAlert className="size-3.5 text-[var(--warning-text)]" />}
          </div>
          <p className="mt-0.5 text-[11px] text-[var(--text-muted)]">
            {snapshot === undefined ? t.app.loading : snapshot ? interpolate(s.scanned, { time: stamp ?? s.unknown })
              : available ? s.noScan : s.offline}
          </p>
        </div>
        {!expanded && summary && node && (
          <div className="hidden items-center gap-4 text-xs @min-[720px]:flex">
            {(['jobs', 'project', 'shared'] as const).map(key => (
              <span key={key} className="text-[var(--text-secondary)]">
                {s[key]} <span className="font-medium tabular-nums text-[var(--text-primary)]">{formatStorage(summary.sections[key])}</span>
              </span>
            ))}
          </div>
        )}
        <div className="ml-auto flex items-center gap-1">
          <Button variant="outline" size="sm" disabled={!scan && (!available || snapshot === undefined)} onClick={toggleScan}>
            <Icon className={`size-3.5 ${scan ? 'motion-safe:animate-spin' : ''}`} />
            {scan ? s.cancel : snapshot ? s.refresh : s.scan}
          </Button>
          <Button variant="ghost" size="sm" aria-expanded={expanded} onClick={() => {
            setIncludeExternal(false);
            toggle();
          }}>
            {expanded ? s.collapse : s.details}<Chevron className="size-3.5" />
          </Button>
        </div>
      </div>
      {failure && <Alert className="[overflow-wrap:anywhere]">{failure}</Alert>}
      {expanded && (
        <>
          {nodeID && (
            <div className="flex flex-wrap items-center gap-3 border-t border-[var(--border-hairline)] pt-3">
              <Select value={node ? 'node' : 'controller'} disabled={!!scan}
                onValueChange={v => selectController(v === 'controller')}>
                <SelectTrigger aria-label={s.target} className="w-auto max-w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="node">{nodeID}</SelectItem>
                  <SelectItem value="controller">{s.controller}</SelectItem>
                </SelectContent>
              </Select>
              {external && (
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-[var(--text-secondary)]">
                  <input type="checkbox" checked={includeExternal} disabled={!available || !!scan}
                    onChange={event => setIncludeExternal(event.target.checked)} />
                  {s.externalOption}
                </label>
              )}
              {!available && snapshot && <span className="text-xs text-[var(--text-muted)]">{s.offline}</span>}
            </div>
          )}
          {summary && snapshot && (
            <Breakdown snapshot={snapshot} summary={summary} section={section} select={setSection} />
          )}
          {!!summary?.issues.length && (
            <details className="rounded-lg border border-[var(--warning-border)] bg-[var(--warning-soft)] px-3 py-2 text-xs text-[var(--warning-text)]">
              <summary className="cursor-pointer">
                <TriangleAlert className="mx-1 inline size-3.5" />{s.partial} · {summary.issues.length}
              </summary>
              <ul className="mt-2 list-disc space-y-1 pl-5 [overflow-wrap:anywhere]">
                {
                  summary.issues.map((issue, i) => (
                    <li key={i}>{'scope' in issue ? s[issue.scope] : issue.name} · {storageIssue(issue.error, s)}</li>
                  ))
                }
              </ul>
            </details>
          )}
          {snapshot && (section === 'external' && !snapshot.external_scanned ? (
            <Card className="px-4 py-8 text-center text-xs text-[var(--text-muted)]">
              {external ? s.externalHint : s.unsupported}
            </Card>
          ) : <StorageDetails key={section} section={section} snapshot={snapshot} onOpenJob={onOpenJob} />)}
        </>
      )}
    </Card>
  );
}

function Breakdown({ snapshot, summary, section, select }: {
  snapshot: StorageSnapshot;
  summary: ReturnType<typeof storageSummary>;
  section: StorageSection;
  select: (section: StorageSection) => void;
}) {
  const { t } = useI18n();
  const { sections, logs, artifacts, total } = summary;
  const colors = ['bg-blue-500', 'bg-teal-500', 'bg-violet-400', 'bg-slate-400'];
  const keys = ['jobs', 'project', 'shared', 'external'] as const;
  const values = snapshot.node ? [sections.jobs, sections.project, sections.shared] : [
    { bytes: logs, incomplete: total.incomplete },
    { bytes: artifacts, incomplete: total.incomplete },
  ];
  return (
    <>
      <div className="flex h-2 overflow-hidden rounded-full bg-[var(--bg-subtle)]" aria-hidden="true">
        {total.bytes > 0 && values.map((value, i) => (
          <div key={i} style={{ width: `${100 * value.bytes / total.bytes}%` }} className={colors[i]} />
        ))}
      </div>
      {snapshot.node ? (
        <div className="grid grid-cols-2 gap-1.5 @min-[550px]:grid-cols-4">
          {keys.map((key, i) => (
            <button key={key} type="button" aria-pressed={section === key} onClick={() => select(key)}
              className="cursor-pointer rounded-lg border border-transparent px-2 py-1.5 text-left text-xs hover:bg-[var(--bg-hover)] aria-pressed:border-[var(--border-hairline)] aria-pressed:bg-[var(--bg-subtle)]">
              <span className="flex flex-wrap items-center gap-x-1.5 text-[11px] text-[var(--text-secondary)]">
                <span className={`size-2 rounded-full ${colors[i]}`} />
                {t.storage[key]}
                {key === 'external' && <span className="text-[10px] text-[var(--text-muted)]">· {t.storage.excluded}</span>}
              </span>
              <span className="mt-0.5 block font-semibold tabular-nums">
                {key === 'external' && !snapshot.external_scanned ? t.storage.notScanned : formatStorage(sections[key])}
              </span>
            </button>
          ))}
        </div>
      ) : (
        <div className="flex flex-wrap gap-x-5 gap-y-1 text-xs">
          {values.map((value, i) => (
            <span key={i} className="inline-flex items-center gap-1.5">
              <span className={`size-2 rounded-full ${colors[i]}`} />
              <span className="text-[var(--text-secondary)]">{i ? t.storage.artifacts : t.storage.logs}</span>
              <strong className="font-semibold tabular-nums">{formatStorage(value)}</strong>
            </span>
          ))}
        </div>
      )}
    </>
  );
}
