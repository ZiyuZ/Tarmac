import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import type { ExternalResource } from '../../resources';
import type { Node } from '../../types';
import { ConfirmQuestion } from '../ui/ConfirmQuestion';
import { useFeedback } from '../ui/feedback';

export function useReferenceActions(node: Node, mutate: (action: () => Promise<void>) => void) {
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

  return { onUnregister: unregister };
}
