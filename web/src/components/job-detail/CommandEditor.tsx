import { Plus, X } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import { Button } from '../ui/button';
import { FieldLabel, Textarea } from '../ui/input';
import { Hint } from '../ui/tooltip';

interface Props {
  command: string[];
  script: number;
  onChange: (command: string[]) => void;
}

export function CommandEditor({ command, script, onChange }: Props) {
  const { t } = useI18n();
  const c = t.jobConfig;
  const update = (index: number, value: string) => onChange(command.map((arg, i) => i === index ? value : arg));
  if (script >= 0) {
    return (
      <div>
        <FieldLabel htmlFor="edit-command">{script === 2 ? c.script + ' · bash -lc' : c.script}</FieldLabel>
        <Textarea id="edit-command" value={command[script]} onChange={e => update(script, e.target.value)}
          rows={4} autoComplete="off" spellCheck={false} className="font-mono" />
      </div>
    );
  }
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-1">
        <FieldLabel htmlFor="arg-0">{c.argv}</FieldLabel>
        <Button type="button" variant="ghost" size="xs" onClick={() => onChange([...command, ''])}>
          <Plus className="size-3" />{c.add}
        </Button>
      </div>
      {command.map((arg, i) => {
        const remove = interpolate(c.remove, { n: i });
        return (
          <div key={i} className="flex items-start gap-2">
            <label htmlFor={`arg-${i}`} className="w-6 shrink-0 py-2 text-right font-mono text-[11px] text-[var(--text-muted)]">
              {i}
            </label>
            <Textarea id={`arg-${i}`} aria-label={i ? interpolate(c.argument, { n: i }) : c.executable}
              className="min-h-8 min-w-0 flex-1 resize-none px-2 py-1.5 font-mono [field-sizing:content]"
              rows={1} value={arg} autoComplete="off" spellCheck={false} placeholder={i ? c.emptyArgument : c.executable}
              onChange={e => update(i, e.target.value)} />
            {i === 0 ? <span className="w-7" /> : (
              <Hint text={remove}>
                <Button type="button" size="icon-sm" variant="ghost" aria-label={remove}
                  className="hover:text-[var(--danger-text)]" onClick={() => onChange(command.filter((_, j) => i !== j))}>
                  <X className="size-3.5" />
                </Button>
              </Hint>
            )}
          </div>
        );
      })}
    </div>
  );
}
