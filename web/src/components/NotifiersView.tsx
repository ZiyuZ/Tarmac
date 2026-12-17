import { useState, type FormEvent } from 'react';
import { Bell, Plus, Send, Terminal, Trash2, Webhook } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Notifier, NotifierKind } from '../types';
import { NotificationHistory } from './NotificationHistory';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Switch } from './ui/switch';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';
import { errMessage, useFeedback } from './ui/feedback';
import { Alert } from './ui/alert';

type Tab = 'history' | 'archived' | 'channels';

interface NotifiersViewProps {
  notifiers: Notifier[];
  onRefresh?: () => void;
  onOpenJob?: (jobId: string) => void;
  onOpenBatch?: (batchId: string) => void;
}

export function NotifiersView({ notifiers, onRefresh, onOpenJob, onOpenBatch }: NotifiersViewProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [tab, setTab] = useState<Tab>('history');
  const [savingHistory, setSavingHistory] = useState(false);

  // Channel modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [name, setName] = useState('');
  const [kind, setKind] = useState<NotifierKind>('command');
  const [requireTarget, setRequireTarget] = useState(false);
  const [commandTemplate, setCommandTemplate] = useState('');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [headersText, setHeadersText] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [testingChannel, setTestingChannel] = useState<string | null>(null);
  const [testFeedback, setTestFeedback] = useState<Record<string, { ok: boolean; msg: string }>>(
    {},
  );

  const openCreate = () => {
    setName('');
    setKind('command');
    setRequireTarget(false);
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
    setRequireTarget(!!n.config.require_target);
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

    setSubmitting(true);
    try {
      await api.upsertNotifier({
        name: name.trim(),
        kind,
        enabled,
        config: {
          require_target: requireTarget,
          ...(kind === 'command'
            ? { command_template: commandTemplate.trim() }
            : {
                url: webhookUrl.trim(),
                headers: Object.keys(headers).length > 0 ? headers : undefined,
              }),
        },
      });
      onRefresh?.();
      setModalOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save channel');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (notifierName: string) => {
    const ok = await feedback.confirm({
      title: <ConfirmQuestion template={t.notifiers.confirmDelete} name={notifierName} />,
      confirmLabel: t.common.delete,
      destructive: true,
    });
    if (!ok) return;
    try {
      await api.deleteNotifier(notifierName);
      onRefresh?.();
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
          [notifierName]: { ok: true, msg: t.notifiers.testPassed },
        }));
      }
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
    <div className="@container h-full min-h-0">
      <div className="grid h-full min-h-0 grid-cols-[minmax(0,1fr)_auto] grid-rows-[auto_minmax(0,1fr)] gap-y-3 @max-[296px]:grid-rows-[auto_auto_minmax(0,1fr)]">
        <Tabs
          value={tab}
          onValueChange={(v) => setTab(v as Tab)}
          className="@max-[296px]:col-span-2"
        >
          <TabsList className="@max-[375px]:[&>button]:px-1.5">
            <TabsTrigger value="history" disabled={savingHistory}>
              {t.notifiers.tabHistory}
            </TabsTrigger>
            <TabsTrigger value="archived" disabled={savingHistory}>
              {t.batches.archived}
            </TabsTrigger>
            <TabsTrigger value="channels" disabled={savingHistory}>
              <span>{t.notifiers.tabChannels}</span>
              <span className="text-[10px] tabular-nums opacity-70 @max-[375px]:hidden">
                {notifiers.length}
              </span>
            </TabsTrigger>
          </TabsList>
        </Tabs>

        {tab !== 'channels' ? (
          <NotificationHistory
            key={tab}
            archived={tab === 'archived'}
            saving={savingHistory}
            setSaving={setSavingHistory}
            onOpenJob={onOpenJob}
            onOpenBatch={onOpenBatch}
          />
        ) : (
          <>
            <Button
              aria-label={t.notifiers.newNotifier}
              className="justify-self-end @max-[375px]:w-8 @max-[375px]:px-0 @max-[296px]:col-span-2"
              onClick={openCreate}
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="@max-[375px]:hidden">{t.notifiers.newNotifier}</span>
            </Button>
            <div className="col-span-2 min-h-0 overflow-y-auto pb-2">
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
                          {n.config.require_target && (
                            <Badge variant="muted" className="rounded px-1.5 py-0 text-[10px]">
                              {t.notifiers.targetRequired}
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
          </>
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
              {error && <Alert tone="danger">{error}</Alert>}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <FieldLabel htmlFor="notifier-preset-name" required>
                    {t.notifiers.presetName}
                  </FieldLabel>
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

              {kind === 'command' ? (
                <div>
                  <FieldLabel htmlFor="notifier-command-template">
                    {t.notifiers.commandTemplate}
                  </FieldLabel>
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

              <div className="flex flex-wrap gap-x-5 gap-y-2 text-xs text-[var(--text-secondary)]">
                <label className="inline-flex cursor-pointer items-center gap-2">
                  <Switch checked={enabled} onCheckedChange={setEnabled} />
                  {t.notifiers.enabled}
                </label>
                <label className="inline-flex cursor-pointer items-center gap-2">
                  <Switch checked={requireTarget} onCheckedChange={setRequireTarget} />
                  {t.notifiers.targetRequired}
                </label>
              </div>
              {requireTarget && (
                <p className="text-xs text-[var(--text-muted)]">
                  {t.notifiers.targetHint} <code>{name.trim() || 'paseo'}:&lt;target&gt;</code>
                </p>
              )}

              <div className="sticky -bottom-4 -mx-5 flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] bg-[var(--bg-raised)] px-5 py-3">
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
