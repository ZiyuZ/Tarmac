import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { AlertTriangle, CheckCircle2, X, XCircle } from 'lucide-react';
import { useI18n } from '../../i18n';
import { cn } from '../../lib/utils';
import { toneClasses } from './alert';
import { Button } from './button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './dialog';

type ToastKind = 'success' | 'error';
interface ToastItem {
  id: number;
  kind: ToastKind;
  message: string;
  leaving?: boolean;
}

export interface ConfirmOptions {
  title: ReactNode;
  description?: string;
  confirmLabel?: string;
  destructive?: boolean;
}

interface FeedbackApi {
  copy: (text: string, title: string) => Promise<void>;
  success: (message: string) => void;
  error: (message: string) => void;
  confirm: (opts: ConfirmOptions) => Promise<boolean>;
}

const FeedbackContext = createContext<FeedbackApi | null>(null);

export function useFeedback(): FeedbackApi {
  const ctx = useContext(FeedbackContext);
  if (!ctx) throw new Error('useFeedback must be used within FeedbackProvider');
  return ctx;
}

export function errMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function FeedbackProvider({ children }: { children: ReactNode }) {
  const { t } = useI18n();
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [manualCopy, setManualCopy] = useState<{ text: string; title: string }>();
  const nextId = useRef(1);
  const [confirmState, setConfirmState] = useState<
    (ConfirmOptions & { resolve: (v: boolean) => void }) | null
  >(null);

  const dismiss = useCallback((id: number) => {
    setToasts((prev) => prev.map((x) => (x.id === id ? { ...x, leaving: true } : x)));
    window.setTimeout(() => setToasts((prev) => prev.filter((x) => x.id !== id)), 180);
  }, []);

  const push = useCallback(
    (kind: ToastKind, message: string) => {
      const id = nextId.current++;
      setToasts((prev) => [...prev.slice(-3), { id, kind, message }]);
      window.setTimeout(() => dismiss(id), kind === 'error' ? 6000 : 2800);
    },
    [dismiss],
  );

  const api = useMemo<FeedbackApi>(
    () => ({
      copy: async (text, title) => {
        try {
          await navigator.clipboard.writeText(text);
          push('success', t.common.copied);
        } catch {
          setManualCopy({ text, title });
        }
      },
      success: (m) => push('success', m),
      error: (m) => push('error', m),
      confirm: (opts) =>
        new Promise<boolean>((resolve) => setConfirmState({ ...opts, resolve })),
    }),
    [push, t.common.copied],
  );

  const settle = (value: boolean) => {
    confirmState?.resolve(value);
    setConfirmState(null);
  };

  return (
    <FeedbackContext.Provider value={api}>
      {children}

      <div
        className="pointer-events-none fixed bottom-20 right-4 z-[60] flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-2 sm:bottom-4"
        aria-live="polite"
      >
        {toasts.map((item) => (
          <div
            key={item.id}
            role={item.kind === 'error' ? 'alert' : 'status'}
            data-state={item.leaving ? 'closed' : 'open'}
            className={cn(
              'tarmac-toast pointer-events-auto flex items-start gap-2 rounded-lg border px-3 py-2 text-xs shadow-lg backdrop-blur',
              item.kind === 'error' ? toneClasses.danger : toneClasses.success,
              'bg-[var(--bg-raised)]',
            )}
          >
            {item.kind === 'error' ? (
              <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            ) : (
              <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            )}
            <span className="min-w-0 flex-1 break-words">{item.message}</span>
            <button
              type="button"
              aria-label={t.common.close}
              onClick={() => dismiss(item.id)}
              className="shrink-0 rounded p-0.5 opacity-70 transition-opacity hover:opacity-100"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
        ))}
      </div>

      <Dialog open={!!manualCopy} onOpenChange={(open) => !open && setManualCopy(undefined)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{manualCopy?.title}</DialogTitle>
            <DialogDescription>{t.common.manualCopy}</DialogDescription>
          </DialogHeader>
          <DialogBody>
            <code tabIndex={0} className="block select-all whitespace-pre-wrap rounded bg-[var(--code-bg)] p-2 text-xs [overflow-wrap:anywhere]">
              {manualCopy?.text}
            </code>
          </DialogBody>
        </DialogContent>
      </Dialog>

      <Dialog open={confirmState !== null} onOpenChange={(open) => !open && settle(false)}>
        <DialogContent className="max-w-sm">
          {confirmState && (
            <>
              <DialogHeader>
                <DialogTitle className="flex items-center gap-2">
                  {confirmState.destructive && (
                    <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--danger-text)]" />
                  )}
                  {confirmState.title}
                </DialogTitle>
                {confirmState.description && (
                  <DialogDescription>{confirmState.description}</DialogDescription>
                )}
              </DialogHeader>
              <DialogBody className="flex justify-end gap-2 py-3">
                <Button variant="outline" size="sm" onClick={() => settle(false)}>
                  {t.common.cancel}
                </Button>
                <Button
                  size="sm"
                  variant={confirmState.destructive ? 'destructive' : 'default'}
                  autoFocus={!confirmState.destructive}
                  onClick={() => settle(true)}
                >
                  {confirmState.confirmLabel ?? t.common.confirm}
                </Button>
              </DialogBody>
            </>
          )}
        </DialogContent>
      </Dialog>
    </FeedbackContext.Provider>
  );
}
