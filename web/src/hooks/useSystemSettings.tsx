import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { api } from '../api';
import type { SettingsPatch, SystemSettings, UISettings } from '../types';

export type SectionKey = 'appearance' | 'charts' | 'scheduling' | 'data' | 'monitoring' | 'notifications' | 'danger';
type ServiceKey = Exclude<keyof SystemSettings, 'ui'>;
export type UpdateSetting = <K extends ServiceKey>(
  section: SectionKey,
  key: K,
  value: NonNullable<SettingsPatch[K]>,
) => void;

function useControllerSettings() {
  const [settings, setSettings] = useState<SystemSettings>();
  const [connected, setConnected] = useState(false);
  const [fetchFailed, setFetchFailed] = useState(false);
  const [verified, setVerified] = useState(false);
  const [savedSection, setSavedSection] = useState<SectionKey | null>(null);
  const [error, setError] = useState('');
  const revision = useRef(0);
  const fadeTimer = useRef<number>(undefined);
  const canEdit = connected && verified && !!settings && !fetchFailed;
  const receive = useCallback((snapshot: SystemSettings) => {
    revision.current++;
    setSettings(snapshot);
    setVerified(true);
    setFetchFailed(false);
  }, []);

  // Re-read after every subscription. A slower GET must not overwrite a
  // newer settings event received while it was in flight.
  const reload = useCallback(async () => {
    const start = ++revision.current;
    try {
      const snapshot = await api.getSettings();
      if (start === revision.current) receive(snapshot);
    } catch {
      if (start === revision.current) setFetchFailed(true);
    }
  }, [receive]);
  useEffect(() => {
    // A network change may leave an old SSE connection open. Verify the
    // controller itself because loopback can still work without internet.
    const verify = () => {
      setVerified(false);
      void reload();
    };
    if (!connected) {
      setVerified(false);
      return;
    }
    verify();
    window.addEventListener('offline', verify);
    window.addEventListener('online', verify);
    return () => {
      revision.current++;
      window.removeEventListener('offline', verify);
      window.removeEventListener('online', verify);
    };
  }, [connected, reload]);
  useEffect(() => () => window.clearTimeout(fadeTimer.current), []);

  // Serialize partial writes, including rapid changes from the chart controls.
  // Apply only confirmed snapshots, so a rejected edit needs no rollback.
  const queue = useRef(Promise.resolve());
  const save = useCallback(
    (section: SectionKey, patch: SettingsPatch) => {
      if (!canEdit) return;
      setSavedSection(null);
      setError('');
      queue.current = queue.current.then(async () => {
        const start = revision.current;
        try {
          const snapshot = await api.updateSettings(patch);
          if (start === revision.current) receive(snapshot);
          window.clearTimeout(fadeTimer.current);
          setSavedSection(section);
          fadeTimer.current = window.setTimeout(() => setSavedSection(null), 1600);
        } catch (err) {
          setError(err instanceof Error ? err.message : String(err));
          void reload();
        }
      });
    },
    [canEdit, receive, reload],
  );
  const updateSetting: UpdateSetting = (section, key, value) => save(section, { [key]: value });
  const updateUI = useCallback(
    (ui: Partial<UISettings>, section: SectionKey = 'charts') => {
      save(section, { ui });
    },
    [save],
  );
  return {
    settings,
    savedSection,
    error,
    canEdit,
    fetchFailed,
    connected,
    setConnected,
    receive,
    reload,
    updateSetting,
    updateUI,
  };
}

const Context = createContext<ReturnType<typeof useControllerSettings> | null>(null);

export function SettingsProvider({ children }: { children: ReactNode }) {
  const settings = useControllerSettings();
  return <Context.Provider value={settings}>{children}</Context.Provider>;
}

export function useSystemSettings() {
  const value = useContext(Context);
  if (!value) throw new Error('Missing SettingsProvider');
  return value;
}
