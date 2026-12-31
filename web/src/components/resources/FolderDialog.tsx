import { useState } from 'react';
import { interpolate, useI18n } from '../../i18n';
import { validResourceName } from '../../resources';
import { Button } from '../ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog';
import { FieldLabel, Input } from '../ui/input';

interface Props {
  projects: boolean;
  entries: { name: string }[];
  onClose: () => void;
  onSubmit: (name: string, exists: boolean) => void;
}

export function FolderDialog({ projects, entries, onClose, onSubmit }: Props) {
  const { t } = useI18n();
  const r = t.resources;
  const [input, setInput] = useState('');
  const name = input.trim();
  const exists = entries.some(entry => entry.name === name);
  const error = name && !validResourceName(name, projects)
    ? (projects ? r.invalidProject : r.invalidName)
    : !projects && exists ? interpolate(r.exists, { name }) : '';
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{projects ? r.newProject : r.newFolder}</DialogTitle>
          <DialogDescription className="sr-only">
            {projects ? r.projectHint : r.folderName}
          </DialogDescription>
        </DialogHeader>
        <DialogBody>
          <form onSubmit={(e) => {
            e.preventDefault();
            if (name && !error) onSubmit(name, exists);
          }}>
            <FieldLabel htmlFor="resource-name" tip={projects ? r.projectHint : undefined}>{projects ? r.projectName : r.folderName}</FieldLabel>
            <Input id="resource-name" autoFocus value={input} autoComplete="off" aria-invalid={!!error}
              onChange={(e) => setInput(e.target.value)} />
            {error && <p role="alert" className="mt-1 text-xs text-[var(--danger-text)] [overflow-wrap:anywhere]">{error}</p>}
            <div className="mt-4 flex justify-end gap-2">
              <Button type="button" variant="outline" onClick={onClose}>{t.common.cancel}</Button>
              <Button disabled={!name || !!error}>{projects && exists ? r.open : r.create}</Button>
            </div>
          </form>
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
