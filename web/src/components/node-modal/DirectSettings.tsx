import { useI18n } from '../../i18n';
import type { DirectAuthMode, NodeForm } from '../../hooks/useNodeForm';
import { FieldLabel, Input } from '../ui/input';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';

export function DirectSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const {
    canKeepAuth,
    workerUrl,
    setWorkerUrl,
    directAuthMode,
    setDirectAuthMode,
    workerPassword,
    setWorkerPassword,
    rotateToken,
    setRotateToken,
    workerToken,
    setWorkerToken,
  } = form;
  return (
    <div className="space-y-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-3">
      <div>
        <FieldLabel htmlFor="node-worker-url" required>
          {t.nodes.workerUrl}
        </FieldLabel>
        <Input
          id="node-worker-url"
          aria-required="true"
          value={workerUrl}
          onChange={(e) => setWorkerUrl(e.target.value)}
          placeholder={t.nodes.workerUrlPlaceholder}
          className="bg-[var(--bg-surface)] font-mono"
        />
      </div>

      <Tabs
        value={directAuthMode}
        activationMode="manual"
        onValueChange={(v) => setDirectAuthMode(v as DirectAuthMode)}
      >
        <TabsList aria-label={t.nodes.authMode} className="max-w-full max-[350px]:[&>button]:px-1">
          {canKeepAuth && (
            <TabsTrigger value="keep" className="px-2 text-xs">
              {t.nodes.keepAuth}
            </TabsTrigger>
          )}
          <TabsTrigger value="password" className="px-2 text-xs">
            {t.nodes.directAuthPassword}
          </TabsTrigger>
          <TabsTrigger value="token" className="px-2 text-xs">
            {t.nodes.directAuthToken}
          </TabsTrigger>
        </TabsList>
      </Tabs>

      {directAuthMode === 'password' && (
        <div>
          <div className="flex flex-wrap items-start justify-between gap-x-2">
            <FieldLabel htmlFor="node-worker-password" required>
              {t.nodes.workerPassword}
            </FieldLabel>
            {canKeepAuth && (
              <label className="mb-1 flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
                {t.nodes.rotateToken}
                <Switch checked={rotateToken} onCheckedChange={setRotateToken} />
              </label>
            )}
          </div>
          <Input
            id="node-worker-password"
            type="password"
            aria-required="true"
            autoComplete="new-password"
            value={workerPassword}
            onChange={(e) => setWorkerPassword(e.target.value)}
            placeholder={t.nodes.workerPasswordPlaceholder}
            className="bg-[var(--bg-surface)]"
          />
        </div>
      )}
      {directAuthMode === 'token' && (
        <div>
          <FieldLabel htmlFor="node-worker-token" required>
            {t.nodes.workerToken}
          </FieldLabel>
          <Input
            id="node-worker-token"
            type="password"
            aria-required="true"
            autoComplete="off"
            value={workerToken}
            onChange={(e) => setWorkerToken(e.target.value)}
            placeholder={t.nodes.workerTokenPlaceholder}
            className="bg-[var(--bg-surface)] font-mono"
          />
        </div>
      )}
    </div>
  );
}
