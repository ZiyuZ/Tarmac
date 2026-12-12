import { useI18n } from '../../i18n';
import type { NodeForm, SSHMode } from '../../hooks/useNodeForm';
import type { AuthMode } from '../../types';
import { FieldLabel, Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';

export function SshSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const {
    canKeepAuth,
    sshMode,
    setSshMode,
    sshHost,
    setSshHost,
    sshUser,
    setSshUser,
    sshPort,
    setSshPort,
    authMode,
    setAuthMode,
    sshPassword,
    setSshPassword,
    selectableHosts,
    handleSelectConfigHost,
  } = form;
  return (
    <div className="space-y-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-3">
      <Tabs activationMode="manual" value={sshMode} onValueChange={(v) => setSshMode(v as SSHMode)}>
        <TabsList aria-label={t.nodes.kindSsh}>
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
          <FieldLabel htmlFor="node-ssh-host-alias" required>
            {t.nodes.sshHostAlias}
          </FieldLabel>
          {selectableHosts.length > 0 ? (
            <Select value={sshHost} onValueChange={handleSelectConfigHost}>
              <SelectTrigger
                id="node-ssh-host-alias"
                aria-required="true"
                className="bg-[var(--bg-surface)] font-mono"
              >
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
              id="node-ssh-host-alias"
              aria-required="true"
              value={sshHost}
              onChange={(e) => setSshHost(e.target.value)}
              placeholder="gpu-01"
              className="bg-[var(--bg-surface)] font-mono"
            />
          )}
        </div>
      ) : (
        <>
          <div className="grid grid-cols-6 gap-3">
            <div className="col-span-6 sm:col-span-3">
              <FieldLabel htmlFor="node-ssh-host" required>
                {t.nodes.sshHost}
              </FieldLabel>
              <Input
                id="node-ssh-host"
                aria-required="true"
                value={sshHost}
                onChange={(e) => setSshHost(e.target.value)}
                placeholder="10.0.0.5"
                className="bg-[var(--bg-surface)] font-mono"
              />
            </div>
            <div className="col-span-4 sm:col-span-2">
              <FieldLabel htmlFor="node-ssh-user">{t.nodes.sshUser}</FieldLabel>
              <Input
                id="node-ssh-user"
                value={sshUser}
                onChange={(e) => setSshUser(e.target.value)}
                placeholder="ubuntu"
                className="bg-[var(--bg-surface)] font-mono"
              />
            </div>
            <div className="col-span-2 sm:col-span-1">
              <FieldLabel htmlFor="node-ssh-port">{t.nodes.sshPort}</FieldLabel>
              <Input
                id="node-ssh-port"
                type="number"
                value={sshPort}
                onChange={(e) => setSshPort(Number(e.target.value))}
                className="bg-[var(--bg-surface)] tabular-nums font-mono"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <FieldLabel htmlFor="node-auth-mode">{t.nodes.authMode}</FieldLabel>
              <Select value={authMode} onValueChange={(v) => setAuthMode(v as AuthMode)}>
                <SelectTrigger id="node-auth-mode" className="bg-[var(--bg-surface)]">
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
                <FieldLabel htmlFor="node-ssh-password" required={!canKeepAuth}>
                  {t.nodes.sshPassword}
                </FieldLabel>
                <Input
                  id="node-ssh-password"
                  type="password"
                  autoComplete="new-password"
                  aria-required={!canKeepAuth}
                  value={sshPassword}
                  onChange={(e) => setSshPassword(e.target.value)}
                  placeholder={canKeepAuth ? t.nodes.keepExisting : undefined}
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
