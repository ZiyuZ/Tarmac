import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { Check, ChevronDown, ChevronRight, Plus, Trash2, Wifi } from 'lucide-react';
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
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';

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

type SSHMode = 'config' | 'manual';
type DirectAuthMode = 'password' | 'token';

export function NodeModal({ open, editingNode, onClose, onSaved }: NodeModalProps) {
  const { t } = useI18n();
  const isEdit = !!editingNode;

  const [id, setId] = useState('');
  const [kind, setKind] = useState<NodeKind>('ssh');
  const [workerUrl, setWorkerUrl] = useState('');
  const [directAuthMode, setDirectAuthMode] = useState<DirectAuthMode>('password');
  const [workerToken, setWorkerToken] = useState('');
  const [rotateToken, setRotateToken] = useState(false);
  const [sshMode, setSshMode] = useState<SSHMode>('config');
  const [sshConfigHosts, setSshConfigHosts] = useState<string[]>([]);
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
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<NodeTestResult | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setError('');
    setTestResult(null);
    setPassword('');
    setWorkerToken('');
    setRotateToken(false);
    setShowAdvanced(false);

    let cancelled = false;
    api
      .listSSHHosts()
      .then((res) => {
        if (!cancelled) setSshConfigHosts(res.hosts ?? []);
      })
      .catch(() => {
        if (!cancelled) setSshConfigHosts([]);
      });

    if (editingNode) {
      setId(editingNode.id);
      setKind(editingNode.kind);
      setWorkerUrl(editingNode.worker_url ?? '');
      setDirectAuthMode('password');
      const hasManualFields =
        !!editingNode.ssh_user ||
        (!!editingNode.ssh_port && editingNode.ssh_port !== 22) ||
        editingNode.auth_mode === 'password';
      setSshMode(hasManualFields ? 'manual' : 'config');
      setSshHost(editingNode.ssh_host ?? '');
      setSshUser(editingNode.ssh_user ?? '');
      setSshPort(editingNode.ssh_port || 22);
      setAuthMode(editingNode.auth_mode || 'key');
      setWorkRoot(editingNode.work_root || (editingNode.kind === 'direct' ? 'workspaces' : '~/tarmac-work'));
      setDataDir(editingNode.data_dir || (editingNode.kind === 'direct' ? 'data' : '~/.local/share/tarmac/data'));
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
      setWorkerUrl('');
      setDirectAuthMode('password');
      setSshMode('config');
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
    return () => {
      cancelled = true;
    };
  }, [open, editingNode]);

  const selectableHosts = useMemo(() => {
    const list = [...sshConfigHosts];
    if (sshHost && !list.includes(sshHost)) {
      list.unshift(sshHost);
    }
    return list;
  }, [sshConfigHosts, sshHost]);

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

    const isSSH = kind === 'ssh';
    const isDirect = kind === 'direct';
    const isConfigMode = isSSH && sshMode === 'config';

    return {
      id: id.trim(),
      kind,
      worker_url: isDirect ? workerUrl.trim() : undefined,
      token: isDirect && directAuthMode === 'token' && workerToken.trim() ? workerToken.trim() : undefined,
      rotate_token: isDirect && directAuthMode === 'password' && rotateToken ? true : undefined,
      ssh_host: isSSH ? sshHost.trim() : undefined,
      ssh_user: isSSH ? (isConfigMode ? '' : sshUser.trim()) : undefined,
      ssh_port: isSSH ? (isConfigMode ? 0 : sshPort || 22) : undefined,
      auth_mode: isSSH ? (isConfigMode ? 'key' : authMode) : undefined,
      password:
        (isSSH && !isConfigMode && authMode === 'password' && password) ||
        (isDirect && directAuthMode === 'password' && password)
          ? password
          : undefined,
      work_root: workRoot.trim() || (isDirect ? 'workspaces' : '~/tarmac-work'),
      data_dir: dataDir.trim() || (isDirect ? 'data' : '~/.local/share/tarmac/data'),
      nvidia_smi: nvidiaSmi.trim() || 'nvidia-smi',
      priority,
      is_default: isDefault,
      tags,
      env,
    };
  };

  const handleTestConnection = async () => {
    if (kind === 'ssh' && !sshHost.trim()) {
      setTestResult({ ok: false, error: t.nodes.sshHostRequired });
      return;
    }
    if (kind === 'direct' && !workerUrl.trim()) {
      setTestResult({ ok: false, error: t.nodes.workerUrlRequired });
      return;
    }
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
    if (kind === 'ssh' && !sshHost.trim()) {
      setError(t.nodes.sshHostRequired);
      return;
    }
    if (kind === 'direct') {
      if (!workerUrl.trim()) {
        setError(t.nodes.workerUrlRequired);
        return;
      }
      if (!isEdit && !password && !workerToken.trim()) {
        setError(t.nodes.directAuthRequired);
        return;
      }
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

  const handleSelectConfigHost = (alias: string) => {
    setSshHost(alias);
    if (!isEdit && !id.trim()) {
      setId(alias);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-xl">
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
              <Alert tone="danger">
                {error}
              </Alert>
            )}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.nodeId} {!isEdit && <span className="text-[var(--danger-text)]">*</span>}
                </label>
                <Input
                  disabled={isEdit}
                  value={id}
                  onChange={(e) => setId(e.target.value)}
                  placeholder="gpu-4090"
                  className="font-mono"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                  {t.nodes.kind}
                </label>
                <Select
                  value={kind}
                  onValueChange={(v) => {
                    const next = v as NodeKind;
                    setKind(next);
                    if (!isEdit) {
                      if (next === 'direct') {
                        if (workRoot === '~/tarmac-work') setWorkRoot('workspaces');
                        if (dataDir === '~/.local/share/tarmac/data') setDataDir('data');
                      } else {
                        if (workRoot === 'workspaces') setWorkRoot('~/tarmac-work');
                        if (dataDir === 'data') setDataDir('~/.local/share/tarmac/data');
                      }
                    }
                  }}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="ssh">{t.nodes.kindSsh}</SelectItem>
                    <SelectItem value="direct">{t.nodes.kindDirect}</SelectItem>
                    <SelectItem value="local">{t.nodes.kindLocal}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            {kind === 'direct' && (
              <div className="space-y-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.nodes.workerUrl} <span className="text-[var(--danger-text)]">*</span>
                  </label>
                  <Input
                    value={workerUrl}
                    onChange={(e) => setWorkerUrl(e.target.value)}
                    placeholder={t.nodes.workerUrlPlaceholder}
                    className="bg-[var(--bg-surface)] font-mono"
                  />
                </div>

                <Tabs value={directAuthMode} onValueChange={(v) => setDirectAuthMode(v as DirectAuthMode)}>
                  <TabsList className="h-7">
                    <TabsTrigger value="password" className="px-2.5 text-xs">
                      {t.nodes.directAuthPassword}
                    </TabsTrigger>
                    <TabsTrigger value="token" className="px-2.5 text-xs">
                      {t.nodes.directAuthToken}
                    </TabsTrigger>
                  </TabsList>
                </Tabs>

                {directAuthMode === 'password' ? (
                  <div className="space-y-2.5">
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                        {t.nodes.sshPassword}
                      </label>
                      <Input
                        type="password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder={isEdit ? t.nodes.keepExisting : t.nodes.workerPasswordPlaceholder}
                        className="bg-[var(--bg-surface)]"
                      />
                    </div>
                    {isEdit && (
                      <label className="flex items-center justify-between gap-2 text-xs text-[var(--text-secondary)]">
                        <span>{t.nodes.rotateToken}</span>
                        <Switch checked={rotateToken} onCheckedChange={setRotateToken} />
                      </label>
                    )}
                  </div>
                ) : (
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.workerToken}
                    </label>
                    <Input
                      type="password"
                      value={workerToken}
                      onChange={(e) => setWorkerToken(e.target.value)}
                      placeholder={isEdit ? t.nodes.keepExisting : t.nodes.workerTokenPlaceholder}
                      className="bg-[var(--bg-surface)] font-mono"
                    />
                  </div>
                )}
              </div>
            )}
            {kind === 'ssh' && (
              <div className="space-y-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-3">
                <Tabs value={sshMode} onValueChange={(v) => setSshMode(v as SSHMode)}>
                  <TabsList className="h-7">
                    <TabsTrigger value="config" className="px-2.5 text-xs">
                      {t.nodes.sshModeConfig}
                    </TabsTrigger>
                    <TabsTrigger value="manual" className="px-2.5 text-xs">
                      {t.nodes.sshModeManual}
                    </TabsTrigger>
                  </TabsList>
                </Tabs>

                {sshMode === 'config' ? (
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.nodes.sshHostAlias} <span className="text-[var(--danger-text)]">*</span>
                    </label>
                    {selectableHosts.length > 0 ? (
                      <Select value={sshHost} onValueChange={handleSelectConfigHost}>
                        <SelectTrigger className="bg-[var(--bg-surface)] font-mono">
                          <SelectValue placeholder={t.nodes.sshHostPlaceholder} />
                        </SelectTrigger>
                        <SelectContent>
                          {selectableHosts.map((h) => (
                            <SelectItem key={h} value={h} className="font-mono">
                              {h}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    ) : (
                      <Input
                        value={sshHost}
                        onChange={(e) => setSshHost(e.target.value)}
                        placeholder="gpu-01"
                        className="bg-[var(--bg-surface)] font-mono"
                      />
                    )}
                  </div>
                ) : (
                  <>
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-6">
                      <div className="sm:col-span-3">
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.nodes.sshHost} <span className="text-[var(--danger-text)]">*</span>
                        </label>
                        <Input
                          value={sshHost}
                          onChange={(e) => setSshHost(e.target.value)}
                          placeholder="10.0.0.5"
                          className="bg-[var(--bg-surface)] font-mono"
                        />
                      </div>
                      <div className="sm:col-span-2">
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
                      <div className="sm:col-span-1">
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
                  </>
                )}
              </div>
            )}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div className="sm:col-span-2">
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
              <div className="flex items-end pb-1.5">
                <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)] cursor-pointer">
                  <Switch checked={isDefault} onCheckedChange={setIsDefault} />
                  <span>{t.nodes.defaultNode}</span>
                </label>
              </div>
            </div>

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
                              aria-label={t.common.delete}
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
                </div>
              )}
            </div>

            {testResult && (
              <div
                className={`flex items-center gap-2 rounded-lg border px-3 py-2 text-xs ${
                  testResult.ok
                    ? 'border-[var(--success-border)] bg-[var(--success-soft)] text-[var(--success-text)]'
                    : 'border-[var(--danger-border)] bg-[var(--danger-soft)] text-[var(--danger-text)]'
                }`}
              >
                {testResult.ok ? (
                  <>
                    <Check className="h-3.5 w-3.5 shrink-0" />
                    <span className="font-mono tabular-nums">
                      {testResult.resolved_ssh ? `${testResult.resolved_ssh} · ` : ''}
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
