import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import type { ExternalResource } from '../../resources';
import type { Node } from '../../types';
import { ConfirmQuestion } from '../ui/ConfirmQuestion';
import { errMessage, useFeedback } from '../ui/feedback';

export function useReferenceActions(node: Node, mutate: (action: () => Promise<void>) => void, setBusy: (text: string) => void) {
  const { t } = useI18n();
  const r = t.resources;
  const feedback = useFeedback();

  async function unregister(entry: ExternalResource) {
    const confirmed = await feedback.confirm({
      title: <ConfirmQuestion template={r.unregisterQuestion} name={`${entry.project || r.shared}/${entry.name}`} />,
      description: interpolate(r.unregisterHint, { node: node.id }),
      confirmLabel: r.unregister,
      destructive: true,
    });
    if (confirmed) void mutate(async () => { await api.removeExternal(node.id, entry); });
  }

  async function deleteSource(entry: ExternalResource) {
    setBusy(t.app.loading);
    let preview;
    try {
      preview = await api.previewSourceDeletion(node.id, entry);
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
      return;
    } finally {
      setBusy('');
    }
    const confirmed = await feedback.confirm({
      title: (
        <span className="min-w-0">
          <ConfirmQuestion template={r.deleteSourceQuestion} name={entry.name} />
          <code dir="ltr" className="mt-2 block max-h-[28dvh] overflow-auto whitespace-pre-wrap rounded bg-[var(--code-bg)] p-2 text-xs font-normal [overflow-wrap:anywhere]">
            {entry.path}
          </code>
        </span>
      ),
      description: interpolate(preview.is_dir ? r.deleteSourceFolder : r.deleteSourceFile, { node: node.id }),
      confirmLabel: r.deleteSource,
      destructive: true,
    });
    if (confirmed) void mutate(async () => { await api.deleteSource(node.id, entry, preview.source_token); });
  }

  return {
    onUnregister: unregister,
    onDeleteSource: node.status === 'online' && (node.kind === 'local' || node.kind === 'ssh') ? deleteSource : undefined,
  };
}
