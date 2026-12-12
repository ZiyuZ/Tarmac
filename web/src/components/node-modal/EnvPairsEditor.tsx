import { Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { EnvPair } from '../../hooks/useNodeForm';
import { Button } from '../ui/button';
import { Input } from '../ui/input';

interface EnvPairsEditorProps {
  envPairs: EnvPair[];
  setEnvPairs: React.Dispatch<React.SetStateAction<EnvPair[]>>;
}

export function EnvPairsEditor({ envPairs, setEnvPairs }: EnvPairsEditorProps) {
  const { t } = useI18n();
  return (
    <div>
      <div className="mb-1.5 flex items-center justify-between">
        <span className="text-xs font-medium text-[var(--text-secondary)]">{t.nodes.envVars}</span>
        <Button
          type="button"
          size="xs"
          variant="ghost"
          onClick={() => setEnvPairs((prev) => [...prev, { key: '', value: '' }])}
        >
          <Plus className="h-3 w-3" />
          {t.nodes.addVar}
        </Button>
      </div>
      {envPairs.length > 0 && (
        <div className="space-y-2">
          {envPairs.map((pair, idx) => (
            <div key={idx} className="flex items-center gap-2">
              <Input
                aria-label={`${t.nodes.envKey} ${idx + 1}`}
                value={pair.key}
                onChange={(e) => {
                  const next = [...envPairs];
                  next[idx] = { ...next[idx], key: e.target.value };
                  setEnvPairs(next);
                }}
                placeholder="DATA_ROOT"
                className="min-w-0 w-2/5 font-mono"
              />
              <Input
                aria-label={`${t.nodes.envValue} ${idx + 1}`}
                value={pair.value}
                onChange={(e) => {
                  const next = [...envPairs];
                  next[idx] = { ...next[idx], value: e.target.value };
                  setEnvPairs(next);
                }}
                placeholder="/mnt/datasets"
                className="min-w-0 flex-1 font-mono"
              />
              <Button
                type="button"
                size="icon-sm"
                aria-label={`${t.common.delete} ${pair.key || idx + 1}`}
                variant="ghost"
                onClick={() => setEnvPairs((prev) => prev.filter((_, i) => i !== idx))}
                className="hover:text-[var(--danger-text)]"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
