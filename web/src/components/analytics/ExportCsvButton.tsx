import { Download } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Button } from '../ui/button';

export function ExportCsvButton({
  onClick,
  disabled,
}: {
  onClick: () => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  return (
    <Button variant="outline" size="sm" onClick={onClick} disabled={disabled}>
      <Download className="size-3.5" />
      <span className="max-[360px]:sr-only">{t.analytics.csv}</span>
    </Button>
  );
}
