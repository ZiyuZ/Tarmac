import { useState, type SetStateAction } from 'react';
import { environmentValid, jobFields, jobOptions } from '../jobConfig';
import type { EnvPair, Job } from '../types';

export function useJobFields(source?: Job, editing = false) {
  const [fields, setFields] = useState(() => jobFields(source, editing));
  const updateFields = (patch: Partial<typeof fields>) => setFields(prev => ({ ...prev, ...patch }));
  const setEnvPairs = (update: SetStateAction<EnvPair[]>) => setFields(prev => ({
    ...prev,
    envPairs: typeof update === 'function' ? update(prev.envPairs) : update,
  }));
  const options = jobOptions(fields, source);
  return {
    ...fields,
    options,
    updateFields,
    setEnvPairs,
    validEnv: environmentValid(fields.envPairs),
    workspaceCleaned: editing && !!source?.workspace_cleaned,
    // A new job can inherit its source directory from an existing batch.
    missingCleanDir: editing && fields.cleanWorkspace && !options.work_dir,
  };
}

export type JobFields = ReturnType<typeof useJobFields>;
