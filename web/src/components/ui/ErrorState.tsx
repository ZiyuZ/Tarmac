import { useI18n } from '../../i18n';
import { Alert } from './alert';
import { Button } from './button';

export function ErrorState({ message, retry }: { message: string; retry: () => void }) {
  const { t } = useI18n();
  return (
    <Alert tone="danger" className="flex shrink-0 items-center justify-between gap-3">
      <span className="min-w-0 [overflow-wrap:anywhere]">{message}</span>
      <Button variant="outline" size="sm" onClick={retry}>{t.app.refresh}</Button>
    </Alert>
  );
}
