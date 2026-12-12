import { useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type { SystemSettings } from '../types';

export type SectionKey = 'scheduling' | 'monitoring' | 'notifications';

export function useSystemSettings(connected: boolean) {
  const [settings, setSettings] = useState<SystemSettings | null>(null);
  const [fetchFailed, setFetchFailed] = useState(false);
  const [savedSection, setSavedSection] = useState<SectionKey | null>(null);
  const [error, setError] = useState('');
  const fadeTimerRef = useRef<number | null>(null);
  const inFlight = useRef(false);
  const [saving, setSaving] = useState(false);
  const backendDisabled = !connected || fetchFailed;

  useEffect(() => {
    let active = true;
    api
      .getSettings()
      .then((data) => {
        if (!active) return;
        setSettings(data);
        setFetchFailed(false);
      })
      .catch(() => {
        if (active) setFetchFailed(true);
      });
    return () => {
      active = false;
    };
  }, [connected]);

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
    if (backendDisabled || !settings || inFlight.current) return;
    inFlight.current = true;
    setSaving(true);
    setSavedSection(null);
    const next = { ...settings, [key]: value };
    setSettings(next);
    setError('');
    try {
      const updated = await api.updateSettings({ [key]: value });
      if (updated) {
        setSettings(updated);
      }
      setSavedSection(section);
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
      fadeTimerRef.current = window.setTimeout(() => setSavedSection(null), 1800);
    } catch (err) {
      setSettings(settings);
      setError(err instanceof Error ? err.message : 'Failed to save settings');
    } finally {
      inFlight.current = false;
      setSaving(false);
    }
  };

  return { settings, savedSection, error, saving, backendDisabled, updateSetting };
}

export type UpdateSetting = ReturnType<typeof useSystemSettings>['updateSetting'];
