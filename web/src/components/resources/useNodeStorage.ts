import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, api } from '../../api';
import { scanOptions } from '../../storage';
import type { Node, StorageSnapshot } from '../../types';
import { errMessage } from '../ui/feedback';

const EXTERNAL_PREF_KEY = 'tarmac-storage-include-external';

// Track targets that have already triggered a first-visit auto-scan in this browser
// session so failures or user cancellations never cause retry loops.
const autoScannedTargets = new Set<string>();

function loadExternalPref(): boolean {
  try {
    const saved = localStorage.getItem(EXTERNAL_PREF_KEY);
    return saved === null ? true : saved === 'true';
  } catch {
    return true;
  }
}

export interface NodeStorageState {
  targetId: string;
  snapshot: StorageSnapshot | null | undefined;
  scanning: boolean;
  failure: string;
  available: boolean;
  canExternal: boolean;
  includeExternal: boolean;
  setIncludeExternal: (value: boolean) => void;
  toggleScan: () => void;
  reload: () => void;
}

export function useNodeStorage(node?: Node, enabled = true): NodeStorageState {
  const id = node?.id ?? '';
  const { available, external: canExternal } = scanOptions(node);
  const [snapshot, setSnapshot] = useState<StorageSnapshot | null | undefined>(undefined);
  const [scanning, setScanning] = useState(false);
  const [failure, setFailure] = useState('');
  const [reloadSeq, setReloadSeq] = useState(0);
  const [includeExternal, setIncludeExternalState] = useState<boolean>(loadExternalPref);

  const scanRef = useRef<AbortController | null>(null);
  const targetRef = useRef(id);
  targetRef.current = id;

  const setIncludeExternal = useCallback((value: boolean) => {
    setIncludeExternalState(value);
    try {
      localStorage.setItem(EXTERNAL_PREF_KEY, String(value));
    } catch {
      // ignore storage errors
    }
  }, []);

  const runScan = useCallback(async (targetId: string, withExternal: boolean, automatic: boolean) => {
    scanRef.current?.abort();
    const controller = new AbortController();
    scanRef.current = controller;
    setScanning(true);
    setFailure('');
    try {
      const result = await api.scanStorage(targetId, withExternal, controller.signal);
      if (!controller.signal.aborted && targetRef.current === targetId) {
        setSnapshot(result);
      }
    } catch (error) {
      if (controller.signal.aborted || targetRef.current !== targetId) return;
      if (error instanceof ApiError && error.status === 409 && automatic) {
        // Another tab/request is already scanning this node; reload once shortly.
        window.setTimeout(() => {
          if (targetRef.current === targetId) setReloadSeq((n) => n + 1);
        }, 2000);
        return;
      }
      setFailure(errMessage(error));
    } finally {
      if (scanRef.current === controller) {
        scanRef.current = null;
        setScanning(false);
      }
    }
  }, []);

  const toggleScan = useCallback(() => {
    if (scanRef.current) {
      scanRef.current.abort();
      scanRef.current = null;
      setScanning(false);
      return;
    }
    if (!available) return;
    autoScannedTargets.add(id);
    void runScan(id, canExternal && includeExternal, false);
  }, [available, canExternal, id, includeExternal, runScan]);

  const reload = useCallback(() => {
    setReloadSeq((n) => n + 1);
  }, []);

  // Reset scan and snapshot when switching storage target.
  useEffect(() => {
    scanRef.current?.abort();
    scanRef.current = null;
    setScanning(false);
    setFailure('');
    setSnapshot(undefined);
    return () => {
      scanRef.current?.abort();
      scanRef.current = null;
    };
  }, [id]);

  // Fetch cached persisted snapshot; trigger a single automatic scan only when
  // no snapshot exists yet for this target (only while the storage view is active).
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.storageSnapshots(signal, { node: id })
      .then(({ snapshots }) => {
        if (controller.signal.aborted) return;
        const found = snapshots.find((item) => item.node === id) ?? null;
        setSnapshot(found);
        if (found === null && available && !autoScannedTargets.has(id)) {
          autoScannedTargets.add(id);
          void runScan(id, canExternal && includeExternal, true);
        }
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        setSnapshot((prev) => (prev === undefined ? null : prev));
        setFailure(errMessage(error));
      });
    return () => controller.abort();
  }, [enabled, id, reloadSeq, available, canExternal, includeExternal, runScan]);

  return {
    targetId: id,
    snapshot,
    scanning,
    failure,
    available,
    canExternal,
    includeExternal,
    setIncludeExternal,
    toggleScan,
    reload,
  };
}
