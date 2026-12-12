import { Fragment, useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  Bell,
  ChevronDown,
  ChevronRight,
  Plus,
  RefreshCw,
  Send,
  Server,
  Terminal,
  Trash2,
  Webhook,
} from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { Node, NotificationLog, Notifier, NotifierKind } from '../types';
import { formatTimestamp } from '../utils';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { FieldLabel, Input, Textarea } from './ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select';
import { Switch } from './ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from './ui/table';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';
import { errMessage, useFeedback } from './ui/feedback';
import { Alert } from './ui/alert';

interface NotifiersViewProps {
  notifiers: Notifier[];
  nodes: Node[];
  onRefresh: () => void;
}

export function NotifiersView({ notifiers, nodes, onRefresh }: NotifiersViewProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [tab, setTab] = useState<'history' | 'channels'>('history');

  // History state
  const [history, setHistory] = useState<NotificationLog[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState('');
  const [expandedRow, setExpandedRow] = useState<number | null>(null);

  // Channel modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [name, setName] = useState('');
  const [kind, setKind] = useState<NotifierKind>('command');
  const [nodeId, setNodeId] = useState('controller');
  const [commandTemplate, setCommandTemplate] = useState('');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [headersText, setHeadersText] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [testingChannel, setTestingChannel] = useState<string | null>(null);
  const [testFeedback, setTestFeedback] = useState<
    Record<string, { ok: boolean; msg: string }>
  >({});

  const loadHistory = useCallback(async () => {
    setHistoryLoading(true);
    setHistoryError('');
    try {
      const logs = await api.listNotifications(100);
      setHistory(logs ?? []);
    } catch (err) {
      setHistoryError(err instanceof Error ? err.message : 'Failed to load notification history');
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  useEffect(() => {
    if (tab === 'history') {
      loadHistory();
    }
  }, [tab, loadHistory]);

  const openCreate = () => {
    setName('');
    setKind('command');
    setNodeId('controller');
    setCommandTemplate('');
    setWebhookUrl('');
    setHeadersText('');
    setEnabled(true);
    setError('');
    setModalOpen(true);
  };

  const openEdit = (n: Notifier) => {
    setName(n.name);
    setKind(n.kind);
    setNodeId(n.config?.node_id || 'controller');
    setCommandTemplate(n.config?.command_template ?? '');
    setWebhookUrl(n.config?.url ?? '');
    setHeadersText(
      n.config?.headers
        ? Object.entries(n.config.headers)
            .map(([k, v]) => `${k}: ${v}`)
            .join('\n')
        : '',
    );
    setEnabled(n.enabled);
    setError('');
    setModalOpen(true);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (!name.trim()) {
      setError(t.notifiers.nameRequired);
      return;
    }

    const headers: Record<string, string> = {};
    if (kind === 'webhook' && headersText.trim()) {
      for (const line of headersText.split('\n')) {
        const idx = line.indexOf(':');
        if (idx > 0) {
          headers[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
        }
      }
    }

    const selectedNode = nodeId === 'controller' ? undefined : nodeId;

    setSubmitting(true);
    try {
      await api.upsertNotifier({
        name: name.trim(),
        kind,
        enabled,
        config:
          kind === 'command'
            ? {
                command_template: commandTemplate.trim(),
                node_id: selectedNode,
              }
            : {
                url: webhookUrl.trim(),
                headers: Object.keys(headers).length > 0 ? headers : undefined,
                node_id: selectedNode,
              },
      });
      onRefresh();
      setModalOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save channel');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (notifierName: string) => {
    const ok = await feedback.confirm({
      title: interpolate(t.notifiers.confirmDelete, { name: notifierName }),
      confirmLabel: t.common.delete,
      destructive: true,
    });
    if (!ok) return;
    try {
      await api.deleteNotifier(notifierName);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    }
  };

  const handleTest = async (notifierName: string) => {
    setTestingChannel(notifierName);
    try {
      const res = await api.testNotifier(notifierName);
      if (res.error) {
        setTestFeedback((prev) => ({
          ...prev,
          [notifierName]: { ok: false, msg: res.error || t.notifiers.testFailed },
        }));
      } else {
        setTestFeedback((prev) => ({
          ...prev,
          [notifierName]: { ok: true, msg: t.notifiers.testSent },
        }));
      }
      loadHistory();
    } catch (err) {
      setTestFeedback((prev) => ({
        ...prev,
        [notifierName]: {
          ok: false,
          msg: err instanceof Error ? err.message : t.notifiers.testFailed,
        },
      }));
    } finally {
      setTestingChannel(null);
    }
  };

  return (
    <div className="@container flex h-full min-h-0 flex-col gap-3">
      {/* Toolbar: Tabs left, Actions right */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2.5">
        <Tabs value={tab} onValueChange={(v) => setTab(v as 'history' | 'channels')}>
          <TabsList>
            <TabsTrigger value="history">{t.notifiers.tabHistory}</TabsTrigger>
            <TabsTrigger value="channels">
              <span>{t.notifiers.tabChannels}</span>
              <span className="tabular-nums text-[10px] opacity-70">{notifiers.length}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <div className="flex items-center gap-2">
          {tab === 'history' && (
            <Button
              variant="outline"
              size="icon"
              title={t.notifiers.refreshHistory}
              aria-label={t.notifiers.refreshHistory}
              onClick={loadHistory}
              disabled={historyLoading}
            >
              <RefreshCw className={`h-3.5 w-3.5 ${historyLoading ? 'animate-spin' : ''}`} />
            </Button>
          )}
          <Button
            aria-label={t.notifiers.newNotifier}
            title={t.notifiers.newNotifier}
            className="@max-[365px]:w-8 @max-[365px]:px-0"
            onClick={openCreate}
          >
            <Plus className="h-3.5 w-3.5" />
            <span className="@max-[365px]:hidden">{t.notifiers.newNotifier}</span>
          </Button>
        </div>
      </div>

      {/* Tab Body */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {tab === 'history' && (
          <div className="space-y-3 pb-2">
            {historyError && (
              <Alert tone="danger">
                {historyError}
              </Alert>
            )}

            {!history.length && historyLoading && (
              <p role="status" className="py-12 text-center text-xs text-[var(--text-muted)]">{t.app.loading}</p>
            )}
            {!history.length && !historyLoading && !historyError && (
              <Card className="border-dashed px-6 py-12 text-center">
                <Bell className="mx-auto h-6 w-6 text-[var(--text-muted)]" />
                <p className="mt-2 text-sm font-medium text-[var(--text-secondary)]">
                  {t.notifiers.historyEmpty}
                </p>
                <p className="mt-1 text-xs text-[var(--text-muted)]">
                  {t.notifiers.historyEmptyDesc}
                </p>
              </Card>
            )}
            {history.length > 0 && (
              <Card className="overflow-hidden">
                <Table className="table-fixed [overflow-wrap:anywhere] @max-[760px]:block">
                  <TableHeader className="@max-[760px]:sr-only">
                    <TableRow>
                      <TableHead className="w-10" />
                      <TableHead className="w-36">{t.notifiers.colTime}</TableHead>
                      <TableHead className="w-[14%]">{t.notifiers.colChannel}</TableHead>
                      <TableHead className="w-[26%]">{t.notifiers.colTarget}</TableHead>
                      <TableHead className="w-[16%]">{t.notifiers.colEvent}</TableHead>
                      <TableHead className="w-20">{t.notifiers.colStatus}</TableHead>
                      <TableHead>{t.notifiers.colDetails}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody className="@max-[760px]:block">
                    {history.map((item) => {
                      const isExpanded = expandedRow === item.id;
                      const isSent = item.status === 'sent';
                      const hasDetails = Boolean(item.payload || item.error);
                      return (
                        <Fragment key={item.id}>
                          <TableRow
                            onClick={() => hasDetails && setExpandedRow(isExpanded ? null : item.id)}
                            className={`font-mono text-[11px] text-[var(--text-secondary)]
                              @max-[760px]:grid @max-[760px]:grid-cols-[1.75rem_minmax(0,1fr)_auto] @max-[760px]:items-center
                              @max-[760px]:gap-x-2 @max-[760px]:gap-y-1 @max-[760px]:py-2.5 @max-[760px]:pr-3 @max-[760px]:pl-1
                              @max-[760px]:[&>td]:p-0 ${hasDetails ? 'cursor-pointer' : ''}`}
                          >
                            <TableCell className="py-1 pr-0 pl-2 text-[var(--text-muted)] @max-[760px]:row-span-3">
                              {hasDetails && (
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`${t.notifiers.colDetails} · ${item.notifier_name} · ${formatTimestamp(item.created_at)}`}
                                  aria-expanded={isExpanded}
                                >
                                  {isExpanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                                </Button>
                              )}
                            </TableCell>
                            <TableCell className="whitespace-nowrap @max-[760px]:col-start-2 @max-[760px]:row-start-2 @max-[760px]:text-[var(--text-muted)]">
                              {formatTimestamp(item.created_at)}
                            </TableCell>
                            <TableCell className="font-semibold text-[var(--text-primary)] @max-[760px]:col-start-2 @max-[760px]:row-start-1 @max-[760px]:text-xs">
                              {item.notifier_name || '—'}
                            </TableCell>
                            <TableCell className="@max-[760px]:col-span-2 @max-[760px]:col-start-2 @max-[760px]:row-start-3">
                              {[item.batch_id, item.job_id].filter(Boolean).join(' / ') || '—'}
                            </TableCell>
                            <TableCell className="@max-[760px]:col-start-3 @max-[760px]:row-start-2 @max-[760px]:max-w-24 @max-[760px]:text-right">
                              {item.event_type}
                            </TableCell>
                            <TableCell className="font-sans @max-[760px]:col-start-3 @max-[760px]:row-start-1 @max-[760px]:text-right">
                              <Badge variant={isSent ? 'success' : 'destructive'}>
                                {isSent ? t.notifiers.statusSent : t.notifiers.statusFailed}
                              </Badge>
                            </TableCell>
                            <TableCell className="truncate text-[var(--text-muted)] @max-[760px]:hidden">
                              {isExpanded ? null : item.error || item.payload || '—'}
                            </TableCell>
                          </TableRow>
                          {isExpanded && hasDetails && (
                            <TableRow key={`${item.id}-details`} className="bg-[var(--bg-subtle)]/40 @max-[760px]:block">
                              <TableCell colSpan={7} className="p-3 @max-[760px]:block">
                                <div className="space-y-2">
                                  {item.error && (
                                    <div className="rounded-md border border-[var(--danger-border)] bg-[var(--danger-soft)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--danger-text)]">
                                      {item.error}
                                    </div>
                                  )}
                                  {item.payload && (
                                    <pre className="max-h-40 overflow-auto whitespace-pre-wrap rounded-md border border-[var(--border-hairline)] bg-[var(--code-bg)] p-2.5 font-mono text-[11px] text-[var(--text-primary)]">
                                      {item.payload}
                                    </pre>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          )}
                        </Fragment>
                      );
                    })}
                  </TableBody>
                </Table>
              </Card>
            )}
          </div>
        )}

        {tab === 'channels' && (
          <div className="pb-2">
            {notifiers.length === 0 ? (
              <Card className="border-dashed px-6 py-12 text-center">
                <Bell className="mx-auto h-6 w-6 text-[var(--text-muted)]" />
                <p className="mt-2 text-sm font-medium text-[var(--text-secondary)]">
                  {t.notifiers.emptyTitle}
                </p>
                <p className="mt-1 text-xs text-[var(--text-muted)]">{t.notifiers.emptyDesc}</p>
              </Card>
            ) : (
              <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
                {notifiers.map((n) => (
                  <div
                    key={n.name}
                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 hover:bg-[var(--bg-hover)]/40"
                  >
                    <div className="min-w-0 flex-auto basis-52 space-y-1 [overflow-wrap:anywhere]">
                      <div className="flex flex-wrap items-center gap-2">
                        {n.kind === 'command' ? (
                          <Terminal className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                        ) : (
                          <Webhook className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                        )}
                        <span className="font-mono text-xs font-semibold text-[var(--text-primary)]">
                          {n.name}
                        </span>
                        <Badge className="rounded px-1.5 py-0 text-[10px]">{n.kind}</Badge>
                        {n.config?.node_id && (
                          <Badge className="max-w-full rounded px-1.5 py-0 font-mono text-[10px] whitespace-normal">
                            <Server className="h-2.5 w-2.5" />
                            {n.config.node_id}
                          </Badge>
                        )}
                        {!n.enabled && (
                          <Badge variant="muted" className="rounded px-1.5 py-0 text-[10px]">
                            {t.notifiers.disabled}
                          </Badge>
                        )}
                      </div>
                      <code className="block truncate font-mono text-[11px] text-[var(--text-muted)]">
                        {n.kind === 'command' ? n.config?.command_template : n.config?.url}
                      </code>
                    </div>

                    <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
                      {testFeedback[n.name] && (
                        <span
                          className={`text-[11px] font-medium [overflow-wrap:anywhere] ${
                            testFeedback[n.name].ok
                              ? 'text-[var(--success-text)]'
                              : 'text-[var(--danger-text)]'
                          }`}
                        >
                          {testFeedback[n.name].msg}
                        </span>
                      )}
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={testingChannel === n.name}
                        onClick={() => handleTest(n.name)}
                      >
                        <Send className="h-3 w-3" />
                        {testingChannel === n.name ? t.notifiers.testing : t.notifiers.test}
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => openEdit(n)}>
                        {t.notifiers.edit}
                      </Button>
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            size="icon-sm"
                            aria-label={t.notifiers.deleteTooltip}
                            variant="outline"
                            onClick={() => handleDelete(n.name)}
                            className="hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t.notifiers.deleteTooltip}</TooltipContent>
                      </Tooltip>
                    </div>
                  </div>
                ))}
              </Card>
            )}
          </div>
        )}
      </div>

      {/* Add / Edit Channel Dialog */}
      <Dialog open={modalOpen} onOpenChange={(o) => !o && setModalOpen(false)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t.notifiers.modalTitle}</DialogTitle>
            <DialogDescription>{t.notifiers.modalSubtitle}</DialogDescription>
          </DialogHeader>
          <DialogBody>
            <form onSubmit={handleSubmit} className="space-y-4">
              {error && (
                <Alert tone="danger">
                  {error}
                </Alert>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <FieldLabel htmlFor="notifier-preset-name" required>{t.notifiers.presetName}</FieldLabel>
                  <Input
                    id="notifier-preset-name"
                    aria-required="true"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="codex or slack-alerts"
                    className="font-mono"
                  />
                </div>
                <div>
                  <FieldLabel htmlFor="notifier-kind">{t.notifiers.kind}</FieldLabel>
                  <Select value={kind} onValueChange={(v) => setKind(v as NotifierKind)}>
                    <SelectTrigger id="notifier-kind">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="command">{t.notifiers.kindCommand}</SelectItem>
                      <SelectItem value="webhook">{t.notifiers.kindWebhook}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div>
                <FieldLabel htmlFor="notifier-execution-node">{t.notifiers.executionNode}</FieldLabel>
                <Select value={nodeId} onValueChange={setNodeId}>
                  <SelectTrigger id="notifier-execution-node">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="controller">{t.notifiers.controllerDefault}</SelectItem>
                    {nodes.map((node) => (
                      <SelectItem key={node.id} value={node.id}>
                        {node.id} ({node.kind})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {kind === 'command' ? (
                <div>
                  <FieldLabel htmlFor="notifier-command-template">{t.notifiers.commandTemplate}</FieldLabel>
                  <Textarea
                    id="notifier-command-template"
                    rows={3}
                    value={commandTemplate}
                    onChange={(e) => setCommandTemplate(e.target.value)}
                    placeholder={'notify-send Tarmac "$TARMAC_NOTIFY_MESSAGE"'}
                    className="font-mono"
                  />
                </div>
              ) : (
                <>
                  <div>
                    <FieldLabel htmlFor="notifier-webhook-url">{t.notifiers.webhookUrl}</FieldLabel>
                    <Input
                      id="notifier-webhook-url"
                      type="url"
                      value={webhookUrl}
                      onChange={(e) => setWebhookUrl(e.target.value)}
                      placeholder="https://hooks.slack.com/services/..."
                      className="font-mono"
                    />
                  </div>
                  <div>
                    <FieldLabel htmlFor="notifier-headers">{t.notifiers.headers}</FieldLabel>
                    <Textarea
                      id="notifier-headers"
                      rows={2}
                      value={headersText}
                      onChange={(e) => setHeadersText(e.target.value)}
                      placeholder="Authorization: Bearer ..."
                      className="font-mono"
                    />
                  </div>
                </>
              )}

              <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)] cursor-pointer">
                <Switch checked={enabled} onCheckedChange={setEnabled} />
                <span>{t.notifiers.enabled}</span>
              </label>

              <div className="flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] pt-3">
                <Button type="button" variant="outline" onClick={() => setModalOpen(false)}>
                  {t.notifiers.cancel}
                </Button>
                <Button type="submit" disabled={submitting}>
                  {submitting ? t.notifiers.saving : t.notifiers.save}
                </Button>
              </div>
            </form>
          </DialogBody>
        </DialogContent>
      </Dialog>
    </div>
  );
}
