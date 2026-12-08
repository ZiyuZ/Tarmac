import { useEffect, useState, type FormEvent } from 'react';
import { Check, Plus, Trash2, Wifi } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { AuthMode, Node, NodeKind, NodePayload, NodeTestResult } from '../types';
import { Button } from './ui/button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { Input } from './ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select';
import { Switch } from './ui/switch';

interface NodeModalProps {
  open: boolean;
  editingNode: Node | null;
  onClose: () => void;
  onSaved: () => void;
}

interface EnvPair {
  key: string;
  value: string;
}

export function NodeModal({ open, editingNode, onClose, onSaved }: NodeModalProps) {
  const { t } = useI18n();
  const isEdit = !!editingNode;

  const [id, setId] = useState('');
  const [kind, setKind] = useState<NodeKind>('ssh');
  const [sshHost, setSshHost] = useState('');
  const [sshUser, setSshUser] = useState('');
  const [sshPort, setSshPort] = useState(22);
  const [authMode, setAuthMode] = useState<AuthMode>('key');
  const [password, setPassword] = useState('');
  const [workRoot, setWorkRoot] = useState('~/tarmac-work');
  const [dataDir, setDataDir] = useState('~/.local/share/tarmac/data');
  const [nvidiaSmi, setNvidiaSmi] = useState('nvidia-smi');
  const [priority, setPriority] = useState(0);
  const [isDefault, setIsDefault] = useState(false);
  const [tagsText, setTagsText] = useState('');
  const [envPairs, setEnvPairs] = useState<EnvPair[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<NodeTestResult | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setError('');
    setTestResult(null);
    setPassword('');
    if (editingNode) {
      setId(editingNode.id);
      setKind(editingNode.kind);
      setSshHost(editingNode.ssh_host ?? '');
      setSshUser(editingNode.ssh_user ?? '');
      setSshPort(editingNode.ssh_port || 22);
      setAuthMode(editingNode.auth_mode || 'key');
      setWorkRoot(editingNode.work_root || '');
      setDataDir(editingNode.data_dir || '');
      setNvidiaSmi(editingNode.nvidia_smi || 'nvidia-smi');
      setPriority(editingNode.priority || 0);
      setIsDefault(!!editingNode.is_default);
      setTagsText((editingNode.tags ?? []).join(', '));
      setEnvPairs(
        Object.entries(editingNode.env ?? {}).map(([key, value]) => ({ key, value })),
      );
    } else {
      setId('');
      setKind('ssh');
      setSshHost('');
      setSshUser('');
      setSshPort(22);
      setAuthMode('key');
      setWorkRoot('~/tarmac-work');
      setDataDir('~/.local/share/tarmac/data');
      setNvidiaSmi('nvidia-smi');
      setPriority(0);
      setIsDefault(false);
      setTagsText('');
      setEnvPairs([]);
    }
  }, [open, editingNode]);

  const buildPayload = (): NodePayload => {
    const tags = tagsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    const env: Record<string, string> = {};
    for (const pair of envPairs) {
      const k = pair.key.trim();
      if (k) env[k] = pair.value;
    }

    return {
      id: id.trim(),
      kind,
      ssh_host: kind === 'ssh' ? sshHost.trim() : undefined,
      ssh_user: kind === 'ssh' ? sshUser.trim() : undefined,
      ssh_port: kind === 'ssh' ? sshPort : undefined,
      auth_mode: kind === 'ssh' ? authMode : undefined,
      password: kind === 'ssh' && authMode === 'password' && password ? password : undefined,
      work_root: workRoot.trim(),
      data_dir: dataDir.trim(),
      nvidia_smi: nvidiaSmi.trim() || 'nvidia-smi',
      priority,
      is_default: isDefault,
      tags,
      env,
    };
  };

  const handleTestConnection = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await api.testNode(buildPayload());
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        error: err instanceof Error ? err.message : 'Connection test failed',
      });
    } finally {
      setTesting(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (!isEdit && !id.trim()) {
      setError(t.nodes.nodeIdRequired);
      return;
    }

    const payload = buildPayload();

    setSubmitting(true);
    try {
      if (isEdit && editingNode) {
        await api.updateNode(editingNode.id, payload);
      } else {
        await api.createNode(payload);
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save node');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {isEdit
              ? interpolate(t.nodes.modalEditTitle, { id: editingNode?.id ?? '' })
              : t.nodes.modalAddTitle}
          </DialogTitle>
          <DialogDescription>{t.nodes.modalSubtitle}</DialogDescription>
        </DialogHeader>
        <DialogBody>
          <form onSubmit={handleSubmit} className="space-y-4">
            {error && (
              <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300">
                {error}
              </div>
            )}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.nodeId} {!isEdit && <span className="text-rose-500">*</span>}
                </label>
                <Input
                  disabled={isEdit}
                  value={id}
                  onChange={(e) => setId(e.target.value)}
                  placeholder="gpu-4090-a"
                  className="font-mono"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.kind}
                </label>
                <Select value={kind} onValueChange={(v) => setKind(v as NodeKind)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="ssh">{t.nodes.kindSsh}</SelectItem>
                    <SelectItem value="local">{t.nodes.kindLocal}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            {kind === 'ssh' && (
              <div className="space-y-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-3">
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.sshHost}
                    </label>
                    <Input
                      value={sshHost}
                      onChange={(e) => setSshHost(e.target.value)}
                      placeholder="gpu-01 or 10.0.0.5"
                      className="bg-[var(--bg-surface)] font-mono"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.sshUser}
                    </label>
                    <Input
                      value={sshUser}
                      onChange={(e) => setSshUser(e.target.value)}
                      placeholder="ubuntu"
                      className="bg-[var(--bg-surface)] font-mono"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.sshPort}
                    </label>
                    <Input
                      type="number"
                      value={sshPort}
                      onChange={(e) => setSshPort(Number(e.target.value))}
                      className="bg-[var(--bg-surface)] tabular-nums font-mono"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.authMode}
                    </label>
                    <Select value={authMode} onValueChange={(v) => setAuthMode(v as AuthMode)}>
                      <SelectTrigger className="bg-[var(--bg-surface)]">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="key">{t.nodes.authKey}</SelectItem>
                        <SelectItem value="password">{t.nodes.authPassword}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  {authMode === 'password' && (
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                        {t.nodes.sshPassword} {isEdit && t.nodes.leaveBlankKeep}
                      </label>
                      <Input
                        type="password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder="••••••••"
                        className="bg-[var(--bg-surface)]"
                      />
                    </div>
                  )}
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.workRoot}
                </label>
                <Input
                  value={workRoot}
                  onChange={(e) => setWorkRoot(e.target.value)}
                  placeholder="~/tarmac-work"
                  className="font-mono"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.dataDir}
                </label>
                <Input
                  value={dataDir}
                  onChange={(e) => setDataDir(e.target.value)}
                  placeholder="~/.local/share/tarmac/data"
                  className="font-mono"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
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
                  {t.nodes.priority}
                </label>
                <Input
                  type="number"
                  value={priority}
                  onChange={(e) => setPriority(Number(e.target.value))}
                  className="tabular-nums"
                />
              </div>
              <div className="flex items-end pb-1.5">
                <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)] cursor-pointer">
                  <Switch checked={isDefault} onCheckedChange={setIsDefault} />
                  <span>{t.nodes.defaultNode}</span>
                </label>
              </div>
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                {t.nodes.tags}
              </label>
              <Input
                value={tagsText}
                onChange={(e) => setTagsText(e.target.value)}
                placeholder="4090, wsl2, fast-nvme"
              />
            </div>

            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <label className="text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.envVars}
                </label>
                <Button
                  type="button"
                  size="xs"
                  variant="link"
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
                        value={pair.key}
                        onChange={(e) => {
                          const next = [...envPairs];
                          next[idx] = { ...next[idx], key: e.target.value };
                          setEnvPairs(next);
                        }}
                        placeholder="DATA_ROOT"
                        className="w-1/3 font-mono"
                      />
                      <Input
                        value={pair.value}
                        onChange={(e) => {
                          const next = [...envPairs];
                          next[idx] = { ...next[idx], value: e.target.value };
                          setEnvPairs(next);
                        }}
                        placeholder="/mnt/datasets"
                        className="flex-1 font-mono"
                      />
                      <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        onClick={() => setEnvPairs((prev) => prev.filter((_, i) => i !== idx))}
                        className="hover:text-rose-500"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {testResult && (
              <div
                className={`flex items-center gap-2 rounded-lg border px-3 py-2 text-xs ${
                  testResult.ok
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                    : 'border-rose-500/30 bg-rose-500/10 text-rose-600 dark:text-rose-300'
                }`}
              >
                {testResult.ok ? (
                  <>
                    <Check className="h-3.5 w-3.5 shrink-0" />
                    <span className="font-mono tabular-nums">
                      {interpolate(t.nodes.testOk, {
                        arch: testResult.arch ?? 'unknown',
                        gpus: testResult.gpu_count ?? 0,
                        disk: (testResult.disk_free_gb ?? 0).toFixed(1),
                        ms: testResult.latency_ms ?? 0,
                      })}
                    </span>
                  </>
                ) : (
                  <span className="font-mono">{testResult.error || 'Connection failed'}</span>
                )}
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-hairline)] pt-3">
              <Button
                type="button"
                variant="outline"
                disabled={testing || submitting}
                onClick={handleTestConnection}
              >
                <Wifi className="h-3.5 w-3.5" />
                {testing ? t.nodes.testingConnection : t.nodes.testConnection}
              </Button>
              <div className="flex items-center gap-2">
                <Button type="button" variant="outline" onClick={onClose}>
                  {t.nodes.cancel}
                </Button>
                <Button type="submit" disabled={submitting}>
                  {submitting
                    ? t.nodes.saving
                    : isEdit
                      ? t.nodes.saveChanges
                      : t.nodes.createNode}
                </Button>
              </div>
            </div>
          </form>
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
