import { useI18n } from '../../i18n';
import type { DirectAuthMode, NodeForm } from '../../hooks/useNodeForm';
import { FieldLabel, Input } from '../ui/input';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';

export function DirectSettings({ form }: { form: NodeForm }) {
  const { t } = useI18n();
  const {
    isEdit,
    workerUrl,
    setWorkerUrl,
    directAuthMode,
    setDirectAuthMode,
    password,
    setPassword,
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
            <FieldLabel htmlFor="node-worker-password">{t.nodes.sshPassword}</FieldLabel>
            <Input
              id="node-worker-password"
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
          <FieldLabel htmlFor="node-worker-token">{t.nodes.workerToken}</FieldLabel>
          <Input
            id="node-worker-token"
            type="password"
            value={workerToken}
            onChange={(e) => setWorkerToken(e.target.value)}
            placeholder={isEdit ? t.nodes.keepExisting : t.nodes.workerTokenPlaceholder}
            className="bg-[var(--bg-surface)] font-mono"
          />
        </div>
      )}
    </div>
  );
}
