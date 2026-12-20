import { useState } from 'react';
import { errMessage, useFeedback } from '../components/ui/feedback';
import { useI18n } from '../i18n';

export function useRowActions(onRefresh: () => void) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [busy, setBusy] = useState<ReadonlySet<string>>(() => new Set());

  async function run(id: string, request: () => Promise<unknown>) {
    if (busy.has(id)) return;
    setBusy((prev) => new Set(prev).add(id));
    try {
      await request();
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusy((prev) => {
        const next = new Set(prev);
        next.delete(id);
        return next;
      });
    }
  }

  return { busy, run };
}
