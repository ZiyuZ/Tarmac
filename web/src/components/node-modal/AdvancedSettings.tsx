import { ChevronDown, ChevronRight } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { NodeForm } from '../../hooks/useNodeForm';
import { FieldLabel, Input } from '../ui/input';
import { EnvPairsEditor } from './EnvPairsEditor';

export function AdvancedSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const {
    showAdvanced,
    setShowAdvanced,
    dataDir,
    setDataDir,
    priority,
    setPriority,
    nvidiaSmi,
    setNvidiaSmi,
    tagsText,
    setTagsText,
    envPairs,
    setEnvPairs,
  } = form;
  return (
    <div className="border-t border-[var(--border-hairline)] pt-2">
      <button
        type="button"
        aria-expanded={showAdvanced}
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
              <FieldLabel htmlFor="node-worker-runtime-dir">{t.nodes.workerRuntimeDir}</FieldLabel>
              <Input
                id="node-worker-runtime-dir"
                value={dataDir}
                onChange={(e) => setDataDir(e.target.value)}
                placeholder="~/.local/share/tarmac/data"
                className="font-mono"
              />
            </div>
            <div>
              <FieldLabel htmlFor="node-priority">{t.nodes.priority}</FieldLabel>
              <Input
                id="node-priority"
                type="number"
                value={priority}
                onChange={(e) => setPriority(Number(e.target.value))}
                className="tabular-nums"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <FieldLabel htmlFor="node-nvidia-smi">{t.nodes.nvidiaSmi}</FieldLabel>
              <Input
                id="node-nvidia-smi"
                value={nvidiaSmi}
                onChange={(e) => setNvidiaSmi(e.target.value)}
                placeholder="nvidia-smi"
                className="font-mono"
              />
            </div>
            <div>
              <FieldLabel htmlFor="node-tags">{t.nodes.tags}</FieldLabel>
              <Input
                id="node-tags"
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
