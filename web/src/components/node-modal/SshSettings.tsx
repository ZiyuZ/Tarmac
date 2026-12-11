import { useI18n } from '../../i18n';
import type { NodeForm, SSHMode } from '../../hooks/useNodeForm';
import type { AuthMode } from '../../types';
import { Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';

export function SshSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const { isEdit, sshMode, setSshMode, sshHost, setSshHost, sshUser, setSshUser, sshPort, setSshPort, authMode, setAuthMode, password, setPassword, selectableHosts, handleSelectConfigHost } = form;
  return (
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
  );
}
