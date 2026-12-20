import { useState } from 'react';
import { Bell, Plus, Send, Terminal, Trash2, Webhook } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Notifier } from '../types';
import { NotificationHistory } from './NotificationHistory';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { Card } from './ui/card';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint } from './ui/tooltip';
import { errMessage, useFeedback } from './ui/feedback';
import { NotifierDialog } from './NotifierDialog';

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

  const [dialog, setDialog] = useState<{ channel: Notifier | null }>();
  const [testingChannel, setTestingChannel] = useState<string | null>(null);
  const [testFeedback, setTestFeedback] = useState<Record<string, { ok: boolean; msg: string }>>(
    {},
  );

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
          onValueChange={(v) => {
            if (v === 'history' || v === 'archived' || v === 'channels') setTab(v);
          }}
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
              onClick={() => setDialog({ channel: null })}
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
                        <Button size="sm" variant="outline" onClick={() => setDialog({ channel: n })}>
                          {t.notifiers.edit}
                        </Button>
                        <Hint text={t.notifiers.deleteTooltip}>
                          <Button
                            size="icon-sm"
                            aria-label={t.notifiers.deleteTooltip}
                            variant="outline"
                            onClick={() => handleDelete(n.name)}
                            className="hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </Hint>
                      </div>
                    </div>
                  ))}
                </Card>
              )}
            </div>
          </>
        )}
      </div>
      {dialog && (
        <NotifierDialog channel={dialog.channel} onClose={() => setDialog(undefined)} onRefresh={onRefresh} />
      )}
    </div>
  );
}
