import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { validResourceName } from '../resources';
import { api } from '../api';
import { useI18n } from '../i18n';
import { canKeepCredentials, connectionTestPayload, type NodeConnection } from './nodeConnection';
import { errMessage, parseOptionalSignedInt } from '../utils';
import type { EnvPair, Node, NodeKind, NodePayload, NodeTestResult } from '../types';

export type SSHMode = 'config' | 'manual';
export type DirectAuthMode = 'keep' | 'password' | 'token';

interface UseNodeFormArgs {
  open: boolean;
  editingNode: Node | null;
  onClose: () => void;
  onSaved: () => void;
}

export function useNodeForm({ open, editingNode, onClose, onSaved }: UseNodeFormArgs) {
  const { t } = useI18n();
  const isEdit = !!editingNode;
  const hasManualSSH = !!editingNode && (!!editingNode.ssh_user || (!!editingNode.ssh_port && editingNode.ssh_port !== 22));

  const [id, setId] = useState(editingNode?.id ?? '');
  const [kind, setKind] = useState<NodeKind>(editingNode?.kind ?? 'ssh');
  const [workerUrl, setWorkerUrl] = useState(editingNode?.worker_url ?? '');
  const [authChoice, setDirectAuthMode] = useState<DirectAuthMode>(editingNode?.kind === 'direct' ? 'keep' : 'password');
  const [workerPassword, setWorkerPassword] = useState('');
  const [workerToken, setWorkerToken] = useState('');
  const [rotateToken, setRotateToken] = useState(false);
  const [sshMode, setSshMode] = useState<SSHMode>(hasManualSSH ? 'manual' : 'config');
  const [sshConfigHosts, setSshConfigHosts] = useState<string[]>([]);
  const [sshHost, setSshHost] = useState(editingNode?.ssh_host ?? '');
  const [sshUser, setSshUser] = useState(editingNode?.ssh_user ?? '');
  const [sshPort, setSshPort] = useState(editingNode?.ssh_port || 22);
  const [workRoot, setWorkRoot] = useState(
    editingNode?.work_root || (editingNode?.kind === 'direct' ? 'workspaces' : '~/tarmac-work'),
  );
  const [resourceRoot, setResourceRoot] = useState(editingNode?.resource_root ?? '');
  const [dataDir, setDataDir] = useState(
    editingNode?.data_dir || (editingNode?.kind === 'direct' ? 'data' : '~/.local/share/tarmac/data'),
  );
  const [nvidiaSmi, setNvidiaSmi] = useState(editingNode?.nvidia_smi || 'nvidia-smi');
  const [priorityText, setPriorityText] = useState(String(editingNode?.priority || 0));
  const [isDefault, setIsDefault] = useState(!!editingNode?.is_default);
  const [diskMinimum, setDiskMinimum] = useState(String(editingNode?.disk_guard_min_free_gb || ''));
  const [diskPaths, setDiskPaths] = useState((editingNode?.extra_disk_paths ?? []).join('\n'));
  const [tagsText, setTagsText] = useState((editingNode?.tags ?? []).join(', '));
  const [envPairs, setEnvPairs] = useState<EnvPair[]>(() =>
    Object.entries(editingNode?.env ?? {}).map(([key, value]) => ({ key, value })),
  );
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<NodeTestResult | null>(null);
  const [error, setError] = useState('');

  const testRevision = useRef(0);

  const isSSH = kind === 'ssh';
  const isDirect = kind === 'direct';
  const isConfigMode = isSSH && sshMode === 'config';
  const connection: NodeConnection = {
    kind,
    worker_url: isDirect ? workerUrl.trim() : undefined,
    ssh_host: isSSH ? sshHost.trim() : undefined,
    ssh_user: isSSH ? (isConfigMode ? '' : sshUser.trim()) : undefined,
    ssh_port: isSSH ? (isConfigMode ? 0 : sshPort || 22) : undefined,
  };
  const canKeepAuth = canKeepCredentials(editingNode, connection);
  const directAuthMode = authChoice === 'keep' && !canKeepAuth ? 'password' : authChoice;
  const usesWorkerPassword = isDirect && directAuthMode === 'password';

  useEffect(() => {
    setWorkerPassword('');
    setWorkerToken('');
    setRotateToken(false);
  }, [kind, directAuthMode, workerUrl]);

  useEffect(() => {
    // A late test must not claim success for different inputs.
    testRevision.current++;
    setTesting(false);
    setTestResult(null);
    setError('');
  }, [
    kind, workerUrl, directAuthMode, workerPassword, workerToken,
    sshMode, sshHost, sshUser, sshPort, workRoot, resourceRoot, nvidiaSmi,
  ]);

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    api
      .listSSHHosts()
      .then((res) => {
        if (!cancelled) setSshConfigHosts(res.hosts ?? []);
      })
      .catch(() => {
        if (!cancelled) setSshConfigHosts([]);
      });
    return () => {
      cancelled = true;
    };
  }, [open]);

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

    return {
      id: id.trim(),
      ...connection,
      token: isDirect && directAuthMode === 'token' ? workerToken.trim() : undefined,
      rotate_token: usesWorkerPassword && canKeepAuth && rotateToken ? true : undefined,
      password: usesWorkerPassword ? workerPassword : undefined,
      work_root: workRoot.trim() || (isDirect ? 'workspaces' : '~/tarmac-work'),
      resource_root: resourceRoot.trim(),
      data_dir: dataDir.trim() || (isDirect ? 'data' : '~/.local/share/tarmac/data'),
      nvidia_smi: nvidiaSmi.trim() || 'nvidia-smi',
      priority: parseOptionalSignedInt(priorityText).value ?? 0,
      is_default: isDefault,
      disk_guard_min_free_gb: Number(diskMinimum),
      extra_disk_paths: [...new Set(diskPaths.split('\n').map((p) => p.trim()).filter(Boolean))],
      tags,
      env,
    };
  };

  const connectionError = () => {
    if (kind === 'ssh' && !sshHost.trim()) return t.nodes.sshHostRequired;
    if (kind === 'direct') {
      if (!workerUrl.trim()) return t.nodes.workerUrlRequired;
      const root = resourceRoot.trim();
      if (root && (root.startsWith('~') || !root.split('/').every(part => validResourceName(part, false)))) {
        return t.nodes.resourceRelative;
      }
      if (directAuthMode === 'password' && !workerPassword) return t.nodes.workerPasswordRequired;
      if (directAuthMode === 'token' && !workerToken.trim()) return t.nodes.workerTokenRequired;
    }
    return '';
  };

  const handleTestConnection = async () => {
    const err = connectionError();
    if (err) {
      setTestResult({ ok: false, error: err });
      return;
    }
    const revision = ++testRevision.current;
    setTesting(true);
    setTestResult(null);
    try {
      const payload = connectionTestPayload(buildPayload(), directAuthMode === 'keep');
      const res = await api.testNode(payload);
      if (revision === testRevision.current) setTestResult(res);
    } catch (err) {
      if (revision !== testRevision.current) return;
      setTestResult({
        ok: false,
        error: errMessage(err, 'Connection test failed'),
      });
    } finally {
      if (revision === testRevision.current) setTesting(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const priorityError = parseOptionalSignedInt(priorityText).valid ? '' : t.newJob.priorityInvalid;
    const err = !isEdit && !id.trim()
      ? t.nodes.nodeIdRequired
      : priorityError || connectionError();
    setError(err);
    if (err) {
      if (priorityError) setShowAdvanced(true);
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

  const handleSelectConfigHost = (alias: string) => {
    setSshHost(alias);
    if (!isEdit && !id.trim()) {
      setId(alias);
    }
  };

  return {
    isEdit,
    id, setId, kind, setKind, workerUrl, setWorkerUrl, canKeepAuth, directAuthMode, setDirectAuthMode,
    workerPassword, setWorkerPassword,
    workerToken, setWorkerToken, rotateToken, setRotateToken, sshMode, setSshMode,
    sshHost, setSshHost, sshUser, setSshUser, sshPort, setSshPort,
    resourceRoot, setResourceRoot, workRoot, setWorkRoot, dataDir, setDataDir, nvidiaSmi, setNvidiaSmi,
    diskMinimum, setDiskMinimum, diskPaths, setDiskPaths,
    priorityText, setPriorityText, isDefault, setIsDefault, tagsText, setTagsText, envPairs, setEnvPairs,
    showAdvanced, setShowAdvanced, submitting, testing, testResult, error,
    selectableHosts, handleTestConnection, handleSubmit, handleSelectConfigHost,
  };
}

export type NodeForm = ReturnType<typeof useNodeForm>;
