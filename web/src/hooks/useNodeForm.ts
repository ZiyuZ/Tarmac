import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { validResourceName } from '../resources';
import { api } from '../api';
import { useI18n } from '../i18n';
import { canKeepCredentials, connectionTestPayload, type NodeConnection } from './nodeConnection';
import { parseSignedInt } from '../batchConfig';
import type { EnvPair, AuthMode, Node, NodeKind, NodePayload, NodeTestResult } from '../types';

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

  const [id, setId] = useState('');
  const [kind, setKind] = useState<NodeKind>('ssh');
  const [workerUrl, setWorkerUrl] = useState('');
  const [authChoice, setDirectAuthMode] = useState<DirectAuthMode>('password');
  const [workerPassword, setWorkerPassword] = useState('');
  const [workerToken, setWorkerToken] = useState('');
  const [rotateToken, setRotateToken] = useState(false);
  const [sshMode, setSshMode] = useState<SSHMode>('config');
  const [sshConfigHosts, setSshConfigHosts] = useState<string[]>([]);
  const [sshHost, setSshHost] = useState('');
  const [sshUser, setSshUser] = useState('');
  const [sshPort, setSshPort] = useState(22);
  const [authMode, setAuthMode] = useState<AuthMode>('key');
  const [sshPassword, setSshPassword] = useState('');
  const [workRoot, setWorkRoot] = useState('~/tarmac-work');
  const [resourceRoot, setResourceRoot] = useState('');
  const [dataDir, setDataDir] = useState('~/.local/share/tarmac/data');
  const [nvidiaSmi, setNvidiaSmi] = useState('nvidia-smi');
  const [priorityText, setPriorityText] = useState('0');
  const [isDefault, setIsDefault] = useState(false);
  const [tagsText, setTagsText] = useState('');
  const [envPairs, setEnvPairs] = useState<EnvPair[]>([]);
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
    auth_mode: isSSH ? (isConfigMode ? 'key' : authMode) : undefined,
  };
  const canKeepAuth = canKeepCredentials(editingNode, connection);
  const directAuthMode = authChoice === 'keep' && !canKeepAuth ? 'password' : authChoice;
  const usesSshPassword = connection.auth_mode === 'password';
  const usesWorkerPassword = isDirect && directAuthMode === 'password';

  useEffect(() => {
    setWorkerPassword('');
    setWorkerToken('');
    setRotateToken(false);
  }, [open, kind, directAuthMode, workerUrl]);

  useEffect(() => {
    setSshPassword('');
  }, [open, kind, sshMode, authMode, sshHost, sshUser, sshPort]);

  useEffect(() => {
    // A late test must not claim success for different inputs.
    testRevision.current++;
    setTesting(false);
    setTestResult(null);
    setError('');
  }, [
    open, kind, workerUrl, directAuthMode, workerPassword, workerToken,
    sshMode, authMode, sshHost, sshUser, sshPort, sshPassword, workRoot, resourceRoot, nvidiaSmi,
  ]);

  useEffect(() => {
    if (!open) return;
    setShowAdvanced(false);
    setResourceRoot(editingNode?.resource_root ?? '');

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
      setDirectAuthMode(editingNode.kind === 'direct' ? 'keep' : 'password');
      const hasManualFields =
        !!editingNode.ssh_user ||
        (!!editingNode.ssh_port && editingNode.ssh_port !== 22) ||
        editingNode.auth_mode === 'password';
      setSshMode(hasManualFields ? 'manual' : 'config');
      setSshHost(editingNode.ssh_host ?? '');
      setSshUser(editingNode.ssh_user ?? '');
      setSshPort(editingNode.ssh_port || 22);
      setAuthMode(editingNode.kind === 'ssh' ? editingNode.auth_mode || 'key' : 'key');
      setWorkRoot(editingNode.work_root || (editingNode.kind === 'direct' ? 'workspaces' : '~/tarmac-work'));
      setDataDir(editingNode.data_dir || (editingNode.kind === 'direct' ? 'data' : '~/.local/share/tarmac/data'));
      setNvidiaSmi(editingNode.nvidia_smi || 'nvidia-smi');
      setPriorityText(String(editingNode.priority || 0));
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
      setPriorityText('0');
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

    return {
      id: id.trim(),
      ...connection,
      token: isDirect && directAuthMode === 'token' ? workerToken.trim() : undefined,
      rotate_token: usesWorkerPassword && canKeepAuth && rotateToken ? true : undefined,
      password: usesWorkerPassword ? workerPassword : usesSshPassword ? sshPassword || undefined : undefined,
      work_root: workRoot.trim() || (isDirect ? 'workspaces' : '~/tarmac-work'),
      resource_root: resourceRoot.trim(),
      data_dir: dataDir.trim() || (isDirect ? 'data' : '~/.local/share/tarmac/data'),
      nvidia_smi: nvidiaSmi.trim() || 'nvidia-smi',
      priority: parseSignedInt(priorityText) ?? 0,
      is_default: isDefault,
      tags,
      env,
    };
  };

  const connectionError = (test: boolean) => {
    if (kind === 'ssh' && !sshHost.trim()) return t.nodes.sshHostRequired;
    if (usesSshPassword && !sshPassword) {
      if (!canKeepAuth) return t.nodes.sshPasswordRequired;
      if (test) return t.nodes.sshTestPassword;
    }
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
    const error = connectionError(true);
    if (error) {
      setTestResult({ ok: false, error });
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
        error: err instanceof Error ? err.message : 'Connection test failed',
      });
    } finally {
      if (revision === testRevision.current) setTesting(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const priorityError =
      priorityText.trim() !== '' && parseSignedInt(priorityText) === undefined
        ? t.newJob.priorityInvalid
        : '';
    const error = !isEdit && !id.trim()
      ? t.nodes.nodeIdRequired
      : priorityError || connectionError(false);
    setError(error);
    if (error) {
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
    workerPassword, setWorkerPassword, sshPassword, setSshPassword,
    workerToken, setWorkerToken, rotateToken, setRotateToken, sshMode, setSshMode,
    sshHost, setSshHost, sshUser, setSshUser, sshPort, setSshPort, authMode, setAuthMode,
    resourceRoot, setResourceRoot, workRoot, setWorkRoot, dataDir, setDataDir, nvidiaSmi, setNvidiaSmi,
    priorityText, setPriorityText, isDefault, setIsDefault, tagsText, setTagsText, envPairs, setEnvPairs,
    showAdvanced, setShowAdvanced, submitting, testing, testResult, error,
    selectableHosts, handleTestConnection, handleSubmit, handleSelectConfigHost,
  };
}

export type NodeForm = ReturnType<typeof useNodeForm>;
