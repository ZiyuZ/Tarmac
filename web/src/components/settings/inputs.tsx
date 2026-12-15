import { useEffect, useRef, useState } from 'react';
import { Minus, Plus } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Button } from '../ui/button';

interface UnitNumberInputProps {
  value: number;
  min: number;
  max: number;
  unit: string;
  label?: string;
  disabled?: boolean;
  onCommit: (next: number) => void;
}

export function UnitNumberInput({
  value,
  min,
  max,
  unit,
  label,
  disabled,
  onCommit,
}: UnitNumberInputProps) {
  const [draft, setDraft] = useState(String(value));
  const debounceRef = useRef<number | null>(null);

  useEffect(() => {
    setDraft(String(value));
  }, [value]);

  useEffect(() => {
    return () => {
      if (debounceRef.current !== null) window.clearTimeout(debounceRef.current);
    };
  }, []);

  const commit = (raw: string) => {
    if (disabled) return;
    if (debounceRef.current !== null) {
      window.clearTimeout(debounceRef.current);
      debounceRef.current = null;
    }
    const parsed = Number(raw);
    if (!raw || !Number.isInteger(parsed) || parsed < min || parsed > max) {
      setDraft(String(value));
      return;
    }
    setDraft(String(parsed));
    if (parsed !== value) {
      onCommit(parsed);
    }
  };

  return (
    <div className="flex h-8 w-32 items-center rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-2.5 focus-within:border-[var(--accent)]">
      <input
        type="number"
        aria-label={label}
        min={min}
        max={max}
        value={draft}
        disabled={disabled}
        onChange={(e) => {
          if (disabled) return;
          const val = e.target.value;
          setDraft(val);
          if (debounceRef.current !== null) window.clearTimeout(debounceRef.current);
          if (!val) return;
          debounceRef.current = window.setTimeout(() => {
            const parsed = Number(val);
            if (Number.isInteger(parsed) && parsed >= min && parsed <= max && parsed !== value) {
              onCommit(parsed);
            }
          }, 500);
        }}
        onBlur={() => commit(draft)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault();
            (e.currentTarget as HTMLInputElement).blur();
          }
        }}
        className="w-full bg-transparent text-right font-mono text-xs tabular-nums text-[var(--text-primary)] focus:outline-none [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
      />
      <span className="ml-1.5 shrink-0 select-none text-[11px] text-[var(--text-muted)]">
        {unit}
      </span>
    </div>
  );
}

export function NumericStepper({
  label,
  value,
  min,
  max,
  disabled,
  onChange,
}: {
  label?: string;
  value: number;
  min: number;
  max: number;
  disabled?: boolean;
  onChange: (next: number) => void;
}) {
  const { t } = useI18n();
  return (
    <div role="group" aria-label={label} className="inline-flex h-8 items-center rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] p-0.5">
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t.common.decrease}
        disabled={disabled || value <= min}
        onClick={() => onChange(Math.max(min, value - 1))}
        className="h-7 w-7 rounded-md"
      >
        <Minus className="h-3 w-3" />
      </Button>
      <span className="w-8 text-center font-mono text-xs font-medium tabular-nums text-[var(--text-primary)]">
        {value}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t.common.increase}
        disabled={disabled || value >= max}
        onClick={() => onChange(Math.min(max, value + 1))}
        className="h-7 w-7 rounded-md"
      >
        <Plus className="h-3 w-3" />
      </Button>
    </div>
  );
}
