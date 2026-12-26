import { useEffect, useRef, useState } from 'react';
import type { Batch, Job, JobProgressEvent, Node, SystemSettings } from '../types';

export interface SSEHandlers {
  onNodeDeleted: (id: string) => void;
  onResync: () => void;
  onNodeUpdated?: (node: Node) => void;
  onNotifiersChanged: () => void;
  onBatchesArchived?: (ids: string[]) => void;
  onBatchUpdated?: (batch: Batch) => void;
  onBatchDeleted?: (id: string) => void;
  onQueueReordered?: (priorities: Record<string, number>) => void;
  onJobUpdated?: (job: Job) => void;
  onJobProgress?: (ev: JobProgressEvent) => void;
  onSettingsUpdated: (settings: SystemSettings) => void;
  onSubscribed: () => void;
}

export function useGlobalSSE(handlers: SSEHandlers) {
  const [connected, setConnected] = useState(false);
  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;

  useEffect(() => {
    let es: EventSource | null = null;
    let reconnectTimer: number | null = null;
    let backoffMs = 1000;
    let disposed = false;

    const connect = () => {
      if (disposed) return;
      const source = new EventSource('/api/events');
      es = source;

      source.onopen = () => {
        if (disposed || es !== source) return;
        setConnected(true);
        handlersRef.current.onSubscribed();
        backoffMs = 1000;
      };

      const onJson = <T,>(event: string, handle: (data: T) => void) => {
        source.addEventListener(event, (e) => {
          if (disposed || es !== source || !(e instanceof MessageEvent)) return;
          let data: unknown;
          try {
            data = JSON.parse(e.data);
          } catch {
            return;
          }
          // Only decoding failures are recoverable here. Surface handler errors.
          if (data !== null && typeof data === 'object') handle(data as T);
        });
      };

      onJson<SystemSettings>('settings_updated', (settings) => {
        if (typeof settings.default_max_retries === 'number') handlersRef.current.onSettingsUpdated(settings);
      });

      source.addEventListener('notifiers_changed', () => handlersRef.current.onNotifiersChanged());

      onJson<{ id?: unknown }>('node_deleted', ({ id }) => {
        if (typeof id === 'string') handlersRef.current.onNodeDeleted(id);
      });

      onJson<Node>('node_updated', (data) => {
        if (typeof data.id === 'string' && typeof data.status === 'string') handlersRef.current.onNodeUpdated?.(data);
      });

      onJson<unknown>('batches_archived', (ids) => {
        if (Array.isArray(ids) && ids.every((id) => typeof id === 'string')) {
          handlersRef.current.onBatchesArchived?.(ids);
        }
      });

      onJson<Batch>('batch_updated', (data) => {
        if (typeof data.id === 'string') handlersRef.current.onBatchUpdated?.(data);
      });

      onJson<{ id?: unknown }>('batch_deleted', (data) => {
        if (typeof data?.id === 'string') handlersRef.current.onBatchDeleted?.(data.id);
      });

      onJson<Record<string, number>>('queue_reordered', (priorities) => {
        if (!Array.isArray(priorities) && Object.values(priorities).every(Number.isInteger)) {
          handlersRef.current.onQueueReordered?.(priorities);
        }
      });

      onJson<Job>('job_updated', (data) => {
        if (typeof data.id === 'string' && typeof data.batch_id === 'string' && Array.isArray(data.command)) {
          handlersRef.current.onJobUpdated?.(data);
        }
      });

      onJson<JobProgressEvent>('job_progress', (data) => {
        if (typeof data.job_id === 'string' && typeof data.execution_id === 'string' && data.progress) {
          handlersRef.current.onJobProgress?.(data);
        }
      });

      source.addEventListener('resync', () => {
        if (!disposed && es === source) handlersRef.current.onResync();
      });

      source.onerror = () => {
        if (disposed || es !== source) return;
        setConnected(false);
        source.close();
        es = null;
        if (!disposed) {
          reconnectTimer = window.setTimeout(() => {
            backoffMs = Math.min(backoffMs * 1.5, 10000);
            connect();
          }, backoffMs);
        }
      };
    };

    connect();

    return () => {
      disposed = true;
      if (reconnectTimer !== null) window.clearTimeout(reconnectTimer);
      es?.close();
    };
  }, []);

  return { connected };
}
