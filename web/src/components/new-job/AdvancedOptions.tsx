import type { BatchFailurePolicy, Notifier, NotifyPolicy } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

export function AdvancedOptions({ form, notifiers }: { form: NewJobForm; notifiers: Notifier[] }) {
  const { t } = useI18n();
  const {
    dependsOnText, setDependsOnText, collectGlob, setCollectGlob, minVramMb, setMinVramMb,
    priority, setPriority, maxRetries, setMaxRetries, requireTagsText, setRequireTagsText,
    onFailure, setOnFailure, notifyOn, setNotifyOn, notifierRef, setNotifierRef,
    cleanWorkspace, setCleanWorkspace,
  } = form;
  return (
            <div className="mt-3 space-y-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.dependsOn}
                  </label>
                  <Input
                    value={dependsOnText}
                    onChange={(e) => setDependsOnText(e.target.value)}
                    placeholder="prep-data, j-a1b2c3"
                    className="font-mono"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.collectGlob}
                  </label>
                  <Input
                    value={collectGlob}
                    onChange={(e) => setCollectGlob(e.target.value)}
                    placeholder="*.json,*.png"
                    className="font-mono"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.minVram}
                  </label>
                  <Input
                    type="number"
                    min={0}
                    step={1}
                    value={minVramMb}
                    onChange={(e) => setMinVramMb(Number(e.target.value))}
                    className="tabular-nums"
                  />
                </div>
                <label className="text-xs font-medium text-[var(--text-secondary)]">
                  {t.jobActions.minDisk}
                  <Input type="number" className="mt-1 tabular-nums" min={0}
                    value={form.minDiskGb} onChange={(e) => form.setMinDiskGb(Number(e.target.value))} />
                </label>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.priority}
                  </label>
                  <Input
                    type="number"
                    value={priority}
                    onChange={(e) => setPriority(Number(e.target.value))}
                    className="tabular-nums"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.maxRetries}
                  </label>
                  <Input
                    type="number"
                    min={0}
                    max={10}
                    value={maxRetries}
                    onChange={(e) => setMaxRetries(Number(e.target.value))}
                    className="tabular-nums"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.requireTags}
                  </label>
                  <Input
                    value={requireTagsText}
                    onChange={(e) => setRequireTagsText(e.target.value)}
                    placeholder="4090, nvme"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.onFailure}
                  </label>
                  <Select
                    value={onFailure}
                    onValueChange={(v) => setOnFailure(v as BatchFailurePolicy)}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="continue">{t.policies.continue}</SelectItem>
                      <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.notifyPolicy}
                  </label>
                  <Select
                    value={notifyOn}
                    onValueChange={(v) => setNotifyOn(v as NotifyPolicy)}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="smart">{t.policies.smart}</SelectItem>
                      <SelectItem value="batch_only">{t.policies.batch_only}</SelectItem>
                      <SelectItem value="every_job">{t.policies.every_job}</SelectItem>
                      <SelectItem value="failure_only">{t.policies.failure_only}</SelectItem>
                      <SelectItem value="none">{t.policies.none}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.notifierPreset}
                  </label>
                  <Input
                    list="tarmac-notifiers-list"
                    value={notifierRef}
                    onChange={(e) => setNotifierRef(e.target.value)}
                    placeholder={t.newJob.notifierPlaceholder}
                  />
                  <datalist id="tarmac-notifiers-list">
                    {notifiers.map((n) => (
                      <option key={n.name} value={n.name} />
                    ))}
                  </datalist>
                </div>
              </div>
              <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
                <input
                  type="checkbox"
                  checked={cleanWorkspace}
                  onChange={(e) => setCleanWorkspace(e.target.checked)}
                  className="h-3.5 w-3.5 rounded border-[var(--border-default)] accent-[var(--accent)]"
                />
                <span>{t.newJob.cleanWorkspace}</span>
              </label>
            </div>
  );
}
