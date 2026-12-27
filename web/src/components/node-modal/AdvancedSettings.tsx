import { ChevronDown, ChevronRight } from 'lucide-react';
import { useI18n } from '../../i18n';
import { useSystemSettings } from '../../hooks/useSystemSettings';
import type { NodeForm } from '../../hooks/useNodeForm';
import { FieldLabel, Input } from '../ui/input';
import { EnvPairsEditor } from '../EnvPairsEditor';

export function AdvancedSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const { settings } = useSystemSettings();
  const {
    showAdvanced,
    setShowAdvanced,
    dataDir,
    setDataDir,
    priorityText,
    setPriorityText,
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
                type="text"
                inputMode="numeric"
                value={priorityText}
                onChange={(e) => setPriorityText(e.target.value)}
                placeholder="0"
                className="font-mono tabular-nums"
              />
            </div>
          </div>

          <div>
            <FieldLabel htmlFor="node-resource-root">{t.nodes.resourceRoot}</FieldLabel>
            <Input id="node-resource-root" value={form.resourceRoot} className="font-mono"
              aria-describedby="node-resource-root-hint" placeholder={t.nodes.resourceDefault}
              onChange={(e) => form.setResourceRoot(e.target.value)} />
            <p id="node-resource-root-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">
              {form.kind === 'direct' && <>{t.nodes.resourceRelative} </>}{t.nodes.resourceHint}
            </p>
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

          <div>
            <FieldLabel htmlFor="node-disk-minimum">{t.settings.diskMinimum} (GiB)</FieldLabel>
            <Input
              id="node-disk-minimum"
              type="number"
              min={1}
              max={1048576}
              step={1}
              placeholder={String(settings?.disk_guard.min_free_gb ?? '')}
              value={form.diskMinimum}
              onChange={(e) => form.setDiskMinimum(e.target.value)}
              aria-describedby="node-disk-minimum-hint"
            />
            <p id="node-disk-minimum-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">{t.nodes.diskMinimumHint}</p>
          </div>

          <div>
            <FieldLabel htmlFor="node-disk-paths">{t.nodes.extraDiskPaths}</FieldLabel>
            <textarea
              id="node-disk-paths"
              rows={2}
              className="w-full rounded-md border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2 font-mono text-xs"
              placeholder="/mnt/e"
              value={form.diskPaths}
              aria-describedby="node-disk-hint"
              onChange={(e) => form.setDiskPaths(e.target.value)}
            />
            <p id="node-disk-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">{t.nodes.diskHint}</p>
          </div>

          <EnvPairsEditor envPairs={envPairs} setEnvPairs={setEnvPairs} />
        </div>
      )}
    </div>
  );
}
