import { useState } from 'react';
import { Eye, EyeOff, Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../i18n';
import type { EnvPair } from '../types';
import { Button } from './ui/button';
import { Input, Textarea } from './ui/input';
import { Hint } from './ui/tooltip';

interface EnvPairsEditorProps {
  envPairs: EnvPair[];
  setEnvPairs: React.Dispatch<React.SetStateAction<EnvPair[]>>;
  maskValues?: boolean;
}

export function EnvPairsEditor({ envPairs, setEnvPairs, maskValues }: EnvPairsEditorProps) {
  const { t } = useI18n();
  const [visible, setVisible] = useState<number>();
  function update(index: number, patch: Partial<EnvPair>) {
    setEnvPairs(prev => prev.map((pair, i) => i === index ? { ...pair, ...patch } : pair));
  }
  return (
    <div>
      <div className="mb-1.5 flex items-center justify-between">
        <span className="text-xs font-medium text-[var(--text-secondary)]">{t.nodes.envVars}</span>
        <Button type="button" size="xs" variant="ghost"
          onClick={() => setEnvPairs(prev => [...prev, { key: '', value: '' }])}>
          <Plus className="size-3" />
          {t.nodes.addVar}
        </Button>
      </div>
      <div className="space-y-2">
        {envPairs.map((pair, idx) => {
          const revealed = visible === idx;
          const toggle = revealed ? t.jobConfig.hide : t.jobConfig.show;
          const valueProps = {
            'aria-label': `${t.nodes.envValue} ${idx + 1}`,
            value: pair.value,
            className: 'min-w-0 flex-1 font-mono',
            spellCheck: false,
            onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => update(idx, { value: e.target.value }),
          };
          return (
            <div key={idx} className="flex items-center gap-1.5">
              <Input aria-label={`${t.nodes.envKey} ${idx + 1}`} value={pair.key} autoComplete="off"
                onChange={e => update(idx, { key: e.target.value })} placeholder="DATA_ROOT"
                className="min-w-0 w-2/5 font-mono" />
              {revealed ? (
                <Textarea {...valueProps} rows={1} className="min-w-0 flex-1 font-mono [field-sizing:content]" />
              ) : (
                <Input {...valueProps} type={maskValues ? 'password' : 'text'} placeholder={maskValues ? '' : '/mnt/datasets'}
                  autoComplete={maskValues ? 'new-password' : 'off'} />
              )}
              {maskValues && (
                <Hint text={toggle}>
                  <Button type="button" variant="ghost" size="icon-sm" aria-label={`${toggle} ${pair.key || idx + 1}`}
                    onClick={() => setVisible(revealed ? undefined : idx)}>
                    {revealed ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                  </Button>
                </Hint>
              )}
              <Button type="button" size="icon-sm" aria-label={`${t.common.delete} ${pair.key || idx + 1}`}
                variant="ghost" className="hover:text-[var(--danger-text)]" onClick={() => {
                  setVisible(undefined);
                  setEnvPairs(prev => prev.filter((_, i) => i !== idx));
                }}>
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          );
        })}
      </div>
    </div>
  );
}
