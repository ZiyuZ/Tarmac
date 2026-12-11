import { ChevronDown, ChevronRight } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { NodeForm } from '../../hooks/useNodeForm';
import { Input } from '../ui/input';
import { EnvPairsEditor } from './EnvPairsEditor';

export function AdvancedSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const {
    showAdvanced, setShowAdvanced, dataDir, setDataDir, priority, setPriority,
    nvidiaSmi, setNvidiaSmi, tagsText, setTagsText, envPairs, setEnvPairs,
  } = form;
  return (
    <div className="border-t border-[var(--border-hairline)] pt-2">
      <button
        type="button"
        onClick={() => setShowAdvanced((v) => !v)}
        className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
      >
        {showAdvanced ? (
          <ChevronDown className="h-3.5 w-3.5" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5" />
        )}
        <span>{t.nodes.advancedSettings}</span>
      </button>

      {showAdvanced && (
        <div className="mt-3 space-y-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                {t.nodes.workerRuntimeDir}
              </label>
              <Input
                value={dataDir}
                onChange={(e) => setDataDir(e.target.value)}
                placeholder="~/.local/share/tarmac/data"
                className="font-mono"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                {t.nodes.priority}
              </label>
              <Input
                type="number"
                value={priority}
                onChange={(e) => setPriority(Number(e.target.value))}
                className="tabular-nums"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                {t.nodes.nvidiaSmi}
              </label>
              <Input
                value={nvidiaSmi}
                onChange={(e) => setNvidiaSmi(e.target.value)}
                placeholder="nvidia-smi"
                className="font-mono"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                {t.nodes.tags}
              </label>
              <Input
                value={tagsText}
                onChange={(e) => setTagsText(e.target.value)}
                placeholder="4090, wsl2"
              />
            </div>
          </div>

          <EnvPairsEditor envPairs={envPairs} setEnvPairs={setEnvPairs} />
        </div>
      )}
    </div>
  );
}
