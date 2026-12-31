import { InfoTip } from './ui/InfoTip';
import { useState, type FormEvent } from 'react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Notifier, NotifierKind } from '../types';
import { Alert } from './ui/alert';
import { Button } from './ui/button';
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

interface NotifierDialogProps {
  channel: Notifier | null;
  onClose: () => void;
  onRefresh?: () => void;
}

export function NotifierDialog({ channel, onClose, onRefresh }: NotifierDialogProps) {
  const { t } = useI18n();
  const [name, setName] = useState(channel?.name ?? '');
  const [kind, setKind] = useState<NotifierKind>(channel?.kind ?? 'command');
  const [requireTarget, setRequireTarget] = useState(!!channel?.config?.require_target);
  const [commandTemplate, setCommandTemplate] = useState(channel?.config?.command_template ?? '');
  const [webhookUrl, setWebhookUrl] = useState(channel?.config?.url ?? '');
  const [headersText, setHeadersText] = useState(() =>
    Object.entries(channel?.config?.headers ?? {}).map(([k, v]) => `${k}: ${v}`).join('\n'),
  );
  const [enabled, setEnabled] = useState(channel?.enabled ?? true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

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
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : t.common.actionFailed);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t.notifiers.modalTitle}</DialogTitle>
          <DialogDescription className="sr-only">{t.notifiers.modalSubtitle}</DialogDescription>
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
                <Select value={kind} onValueChange={(v) => {
                    if (v === 'command' || v === 'webhook') setKind(v);
                  }}>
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
                  <FieldLabel htmlFor="notifier-headers" tip={t.notifiers.headersHint}>{t.notifiers.headers}</FieldLabel>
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
              <div className="flex items-center gap-1">
                <label className="inline-flex cursor-pointer items-center gap-2">
                  <Switch checked={requireTarget} onCheckedChange={setRequireTarget} />
                  {t.notifiers.targetRequired}
                </label>
                <InfoTip label={t.notifiers.targetRequired} text={t.notifiers.targetHint + ' ' + (name.trim() || 'paseo') + ':<target>'} />
              </div>
            </div>

            <div className="sticky -bottom-4 -mx-5 flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] bg-[var(--bg-raised)] px-5 py-3">
              <Button type="button" variant="outline" onClick={() => onClose()}>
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
  );
}
