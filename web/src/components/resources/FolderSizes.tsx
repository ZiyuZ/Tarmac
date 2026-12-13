import { useEffect, useState } from 'react';
import { Calculator, LoaderCircle, Square } from 'lucide-react';
import { api } from '../../api';
import { useI18n } from '../../i18n';
import type { ResourceEntry, ResourceLocation } from '../../resources';
import { Button } from '../ui/button';
import { errMessage, useFeedback } from '../ui/feedback';
import { Hint } from '../ui/tooltip';

// Mounted only while this listing is current. Navigating, refreshing or
// changing files cancels the recursive scan without starting another one.
export function FolderSizes({ location, onLoad }: {
  location: ResourceLocation;
  onLoad: (entries: ResourceEntry[]) => void;
}) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [scan, setScan] = useState<AbortController>();
  useEffect(() => () => scan?.abort(), [scan]);

  async function toggle() {
    if (scan) {
      scan.abort();
      setScan(undefined);
      return;
    }
    const controller = new AbortController();
    setScan(controller);
    try {
      const { entries } = await api.listResources(location, controller.signal, true);
      if (!controller.signal.aborted) onLoad(entries ?? []);
    } catch (error) {
      if (!controller.signal.aborted) feedback.error(errMessage(error));
    } finally {
      if (!controller.signal.aborted) setScan(undefined);
    }
  }

  const label = scan ? t.resources.cancelSizes : t.resources.calculateSizes;
  return (
    <Hint text={label}>
      <Button variant="ghost" size="icon" className="relative" aria-label={label} onClick={toggle}>
        {scan ? (
          <>
            <LoaderCircle className="size-5 text-[var(--accent)] motion-safe:animate-spin" />
            <Square className="absolute size-1.5 fill-current" />
          </>
        ) : <Calculator className="size-3.5" />}
      </Button>
    </Hint>
  );
}
