import { useState } from 'react';
import { interpolate, useI18n } from '../../i18n';
import {
  validExternalPath, validResourceName, type ExternalRegistration, type ExternalResource,
} from '../../resources';
import { Button } from '../ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog';
import { FieldLabel, Input } from '../ui/input';

interface Props {
  entry?: ExternalResource;
  entries: ExternalResource[];
  project?: string;
  files: { name: string }[];
  saving: boolean;
  onClose: () => void;
  onSave: (entry: ExternalRegistration) => void;
}

export function ExternalDialog({ entry, entries, project: selected, files, saving, onClose, onSave }: Props) {
  const { t } = useI18n();
  const r = t.resources;
  const [project, setProject] = useState(selected ?? '');
  const [name, setName] = useState(entry?.name ?? '');
  const [path, setPath] = useState(entry?.path ?? '');
  const duplicates = !entry && (entries.some(e => e.name === name && e.project === project) ||
    (selected !== undefined && files.some(file => file.name === name)));
  const error = project && !validResourceName(project, true) ? r.invalidProject
    : name && (!validResourceName(name, false) || /\p{Cc}/u.test(name)) ? r.invalidResource
    : duplicates ? interpolate(r.exists, { name })
    : path && !validExternalPath(path) ? r.invalidPath : '';
  const disabled = saving || !!error || (selected !== '' && !project) || !name || !path || entry?.path === path;

  return (
    <Dialog open onOpenChange={open => { if (!open && !saving) onClose(); }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{entry ? r.editPath : r.register}</DialogTitle>
          <DialogDescription>{r.externalHint}</DialogDescription>
        </DialogHeader>
        <DialogBody>
          <form className="space-y-3" onSubmit={e => {
            e.preventDefault();
            if (!disabled) onSave({ project, name, path, token: entry?.token });
          }}>
            {selected === undefined ? (
              <div>
                <FieldLabel htmlFor="external-project">{r.projectName}</FieldLabel>
                <Input id="external-project" value={project} autoComplete="off" onChange={e => setProject(e.target.value)} />
                <p className="mt-1 text-xs text-[var(--text-muted)]">{r.projectHint}</p>
              </div>
            ) : (
              <p className="text-xs font-medium [overflow-wrap:anywhere]">
                {selected || r.shared}{entry && ' / ' + entry.name}
              </p>
            )}
            {!entry && (
              <div>
                <FieldLabel htmlFor="external-name">{r.name}</FieldLabel>
                <Input id="external-name" value={name} autoComplete="off" onChange={e => setName(e.target.value)} />
              </div>
            )}
            <div>
              <FieldLabel htmlFor="external-path">{r.absolutePath}</FieldLabel>
              <Input id="external-path" className="font-mono" autoComplete="off" spellCheck={false}
                value={path} placeholder="/mnt/data/dataset" onChange={e => setPath(e.target.value)} />
            </div>
            {error && <p role="alert" className="text-xs text-[var(--danger-text)] [overflow-wrap:anywhere]">{error}</p>}
            <div className="flex justify-end gap-2 pt-1">
              <Button type="button" variant="outline" disabled={saving} onClick={onClose}>{t.common.cancel}</Button>
              <Button disabled={disabled}>{entry ? t.nodes.saveChanges : r.register}</Button>
            </div>
          </form>
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
