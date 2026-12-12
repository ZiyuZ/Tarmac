import { useSyncExternalStore } from 'react';
import { Download } from 'lucide-react';
import { useI18n } from '../../i18n';
import { installState, installWebApp, subscribeInstall } from '../../pwa';
import { Button } from '../ui/button';
import { useFeedback } from '../ui/feedback';
import { SettingRow } from './shared';

export function InstallApp() {
  const { t } = useI18n();
  const feedback = useFeedback();
  const state = useSyncExternalStore(subscribeInstall, installState);
  if (state === 'installed') return null;

  const copy = t.settings.install;
  return (
    <SettingRow label={copy.title} desc={copy[state]}>
      {state === 'prompt' && (
        <Button variant="outline" size="sm" onClick={() => installWebApp().catch(() => feedback.error(copy.error))}>
          <Download className="size-3.5" />
          {copy.action}
        </Button>
      )}
    </SettingRow>
  );
}
