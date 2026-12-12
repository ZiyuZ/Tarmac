import { ArrowRightLeft } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Button } from './button';
import { Hint } from './tooltip';

interface Props {
  pressed: boolean;
  disabled: boolean;
  onToggle: () => void;
}

export function TransposeButton({ pressed, disabled, onToggle }: Props) {
  const { t } = useI18n();
  return (
    <Hint text={t.metrics.transpose}>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t.metrics.transpose}
        aria-pressed={pressed}
        disabled={disabled}
        className="text-[var(--text-muted)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)]"
        onClick={onToggle}
      >
        <ArrowRightLeft className="size-3.5 -rotate-45" />
      </Button>
    </Hint>
  );
}
