import { useEffect, useState } from 'react';
import { api } from '../../api';
import type { ExternalResource, ResourceEntry, ResourceLocation } from '../../resources';
import { errMessage } from '../ui/feedback';

interface Listing<T> {
  revision: number;
  entries?: T[];
  error?: string;
}

// References belong to the controller. They remain usable while a worker is
// slow, offline or unable to read its managed directory.
export function useDirectory(location: ResourceLocation, online: boolean) {
  const [revision, setRevision] = useState(0);
  const [files, setFiles] = useState<Listing<ResourceEntry> & { location: ResourceLocation; sizes?: boolean }>();
  const [refs, setRefs] = useState<Listing<ExternalResource>>();
  const { node, scope, parts } = location;
  const atRoot = parts.length <= (scope === 'project' ? 1 : 0);

  useEffect(() => {
    if (!online) {
      setFiles(undefined);
      return;
    }
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.listResources(location, signal).then(({ entries }) => {
      if (!controller.signal.aborted) setFiles({ location, revision, entries: entries ?? [] });
    }).catch(error => {
      if (!controller.signal.aborted) setFiles({ location, revision, error: errMessage(error) });
    });
    return () => controller.abort();
  }, [online, location, revision]);

  useEffect(() => {
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.listExternal(node, signal).then(({ entries }) => {
      if (!controller.signal.aborted) setRefs({ revision, entries: entries ?? [] });
    }).catch(error => {
      if (!controller.signal.aborted) setRefs({ revision, error: errMessage(error) });
    });
    return () => controller.abort();
  }, [node, revision]);

  const current = online && files?.location === location ? files : undefined;
  return {
    atRoot,
    current,
    references: atRoot ? refs : undefined,
    loadingFiles: online && current?.revision !== revision,
    loadingRefs: atRoot && refs?.revision !== revision,
    refresh: () => setRevision(n => n + 1),
    showSizes: (entries: ResourceEntry[]) => setFiles({ location, revision, entries, sizes: true }),
  };
}
