import { Wifi } from 'lucide-react';
import { interpolate, useI18n } from '../i18n';
import type { Node, NodeKind } from '../types';
import { useNodeForm } from '../hooks/useNodeForm';
import { Button } from './ui/button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { FieldLabel, Input } from './ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Switch } from './ui/switch';
import { Alert } from './ui/alert';
import { DirectSettings } from './node-modal/DirectSettings';
import { SshSettings } from './node-modal/SshSettings';
import { AdvancedSettings } from './node-modal/AdvancedSettings';
import { TestResultPanel } from './node-modal/TestResultPanel';

interface NodeModalProps {
  open: boolean;
  editingNode: Node | null;
  onClose: () => void;
  onSaved: () => void;
}

export function NodeModal({ open, editingNode, onClose, onSaved }: NodeModalProps) {
  const { t } = useI18n();
  const form = useNodeForm({ open, editingNode, onClose, onSaved });
  const {
    isEdit,
    id,
    setId,
    kind,
    setKind,
    workRoot,
    setWorkRoot,
    dataDir,
    setDataDir,
    isDefault,
    setIsDefault,
    submitting,
    testing,
    testResult,
    error,
    handleTestConnection,
    handleSubmit,
  } = form;

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {isEdit
              ? interpolate(t.nodes.modalEditTitle, { id: editingNode?.id ?? '' })
              : t.nodes.modalAddTitle}
          </DialogTitle>
          <DialogDescription className="sr-only">{t.nodes.modalSubtitle}</DialogDescription>
        </DialogHeader>
        <DialogBody>
          <form onSubmit={handleSubmit} className="space-y-4">
            {error && <Alert tone="danger">{error}</Alert>}

            <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 sm:grid-cols-2">
              <div>
                <FieldLabel htmlFor="node-id" required={!isEdit}>
                  {t.nodes.nodeId}
                </FieldLabel>
                <Input
                  id="node-id"
                  aria-required={!isEdit}
                  disabled={isEdit}
                  value={id}
                  onChange={(e) => setId(e.target.value)}
                  placeholder="gpu-4090"
                  className="font-mono"
                />
              </div>
              <div>
                <FieldLabel htmlFor="node-kind">{t.nodes.kind}</FieldLabel>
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
                  <SelectTrigger id="node-kind">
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

            {kind === 'direct' && <DirectSettings form={form} />}
            {kind === 'ssh' && <SshSettings form={form} />}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div className="sm:col-span-2">
                <FieldLabel htmlFor="node-work-root">{t.nodes.workRoot}</FieldLabel>
                <Input
                  id="node-work-root"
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

            <AdvancedSettings form={form} />

            {testResult && <TestResultPanel testResult={testResult} />}

            <div className="sticky -bottom-4 -mx-5 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-hairline)] bg-[var(--bg-raised)] px-5 py-3">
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
                <Button type="submit" disabled={submitting || testing}>
                  {submitting ? t.nodes.saving : isEdit ? t.nodes.saveChanges : t.nodes.createNode}
                </Button>
              </div>
            </div>
          </form>
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
