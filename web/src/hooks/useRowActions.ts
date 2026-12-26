import { useRef, useState } from 'react';
import { errMessage, useFeedback } from '../components/ui/feedback';
import { useI18n } from '../i18n';

export type RowActions = ReturnType<typeof useRowActions>;

export function useRowActions(onRefresh: () => void | Promise<void>) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const inFlight = useRef(new Set<string>());
  const [busy, setBusy] = useState<ReadonlySet<string>>(() => new Set());

  async function run(id: string, request: () => Promise<unknown>) {
    // The list, its menu and the detail pane can all act on the same row.
    // Reserve synchronously, including the time spent refreshing stale controls.
    const pending = inFlight.current;
    if (pending.has(id)) return;
    pending.add(id);
    setBusy(new Set(pending));
    try {
      await request();
      await onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      pending.delete(id);
      setBusy(new Set(pending));
    }
  }

  return { busy, run };
}
