import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { AuthMode, Node, NodeKind, NodePayload, NodeTestResult } from '../types';

export interface EnvPair {
  key: string;
  value: string;
}

export type SSHMode = 'config' | 'manual';
export type DirectAuthMode = 'password' | 'token';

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

  return {
    isEdit,
    id, setId, kind, setKind, workerUrl, setWorkerUrl, directAuthMode, setDirectAuthMode,
    workerToken, setWorkerToken, rotateToken, setRotateToken, sshMode, setSshMode,
    sshHost, setSshHost, sshUser, setSshUser, sshPort, setSshPort, authMode, setAuthMode,
    password, setPassword, workRoot, setWorkRoot, dataDir, setDataDir, nvidiaSmi, setNvidiaSmi,
    priority, setPriority, isDefault, setIsDefault, tagsText, setTagsText, envPairs, setEnvPairs,
    showAdvanced, setShowAdvanced, submitting, testing, testResult, error,
    selectableHosts, handleTestConnection, handleSubmit, handleSelectConfigHost,
  };
}

export type NodeForm = ReturnType<typeof useNodeForm>;
