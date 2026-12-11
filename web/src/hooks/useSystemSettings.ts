import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type { SystemSettings } from '../types';

export const DEFAULT_SETTINGS: SystemSettings = {
  usage_sample_interval_sec: 10,
  usage_retention_hours: 72,
  default_max_retries: 1,
  default_on_failure: 'continue',
  cancel_grace_seconds: 5,
  external_gpu_busy_mb: 1024,
  default_notify_on: 'smart',
  default_notify_debounce_sec: 30,
  artifact_max_mb: 100,
};

export type SectionKey = 'scheduling' | 'monitoring' | 'notifications';

export function useSystemSettings(connected: boolean) {
  const [settings, setSettings] = useState<SystemSettings>(DEFAULT_SETTINGS);
  const [fetchFailed, setFetchFailed] = useState(false);
  const [savedSection, setSavedSection] = useState<SectionKey | null>(null);
  const [error, setError] = useState('');
  const fadeTimerRef = useRef<number | null>(null);
  const hasFetchedRef = useRef(false);

  const backendDisabled = !connected || fetchFailed;

  const fetchSettings = useCallback(() => {
    api
      .getSettings()
      .then((s) => {
        setFetchFailed(false);
        if (s) {
          setSettings((prev) => ({ ...prev, ...s }));
        }
      })
      .catch(() => {
        setFetchFailed(true);
      });
  }, []);

  useEffect(() => {
    if (connected || !hasFetchedRef.current) {
      hasFetchedRef.current = true;
      fetchSettings();
    }
  }, [connected, fetchSettings]);

  useEffect(() => {
    return () => {
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
    };
  }, []);

  const updateSetting = async <K extends keyof SystemSettings>(
    section: SectionKey,
    key: K,
    value: SystemSettings[K],
  ) => {
    if (backendDisabled) return;
    const next = { ...settings, [key]: value };
    setSettings(next);
    setError('');
    try {
      const updated = await api.updateSettings(next);
      if (updated) {
        setSettings((prev) => ({ ...prev, ...updated }));
      }
      setSavedSection(section);
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
      fadeTimerRef.current = window.setTimeout(() => setSavedSection(null), 1800);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save settings');
    }
  };

  return { settings, savedSection, error, backendDisabled, updateSetting };
}

export type UpdateSetting = ReturnType<typeof useSystemSettings>['updateSetting'];
