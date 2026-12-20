import { useEffect, useRef, useState } from 'react';
import type { Batch, Job, JobProgressEvent, Node, SystemSettings } from '../types';

export interface SSEHandlers {
  onNodeUpdated?: (node: Node) => void;
  onNotifiersChanged: () => void;
  onBatchesArchived?: (ids: string[]) => void;
  onBatchUpdated?: (batch: Batch) => void;
  onBatchDeleted?: (id: string) => void;
  onQueueReordered?: (priorities: Record<string, number>) => void;
  onJobUpdated?: (job: Job) => void;
  onJobProgress?: (ev: JobProgressEvent) => void;
  onSettingsUpdated: (settings: SystemSettings) => void;
  onReconnect?: () => void;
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
    let hadConnectedOnce = false;

    const connect = () => {
      if (disposed) return;
      es = new EventSource('/api/events');

      es.onopen = () => {
        setConnected(true);
        if (hadConnectedOnce) {
          handlersRef.current.onReconnect?.();
        }
        hadConnectedOnce = true;
        backoffMs = 1000;
      };

      const onJson = <T,>(event: string, handle: (data: T) => void) => {
        es!.addEventListener(event, (e) => {
          try {
            handle(JSON.parse((e as MessageEvent).data) as T);
          } catch {
            // Ignore malformed SSE payloads.
          }
        });
      };

      onJson<SystemSettings>('settings_updated', (settings) => {
        handlersRef.current.onSettingsUpdated(settings);
      });

      es.addEventListener('notifiers_changed', () => handlersRef.current.onNotifiersChanged());

      onJson<Node>('node_updated', (data) => {
        handlersRef.current.onNodeUpdated?.(data);
      });

      onJson<unknown>('batches_archived', (ids) => {
        if (Array.isArray(ids)) handlersRef.current.onBatchesArchived?.(ids);
      });

      onJson<Batch>('batch_updated', (data) => {
        handlersRef.current.onBatchUpdated?.(data);
      });

      onJson<{ id?: unknown }>('batch_deleted', (data) => {
        if (typeof data?.id === 'string') handlersRef.current.onBatchDeleted?.(data.id);
      });

      onJson<Record<string, number>>('queue_reordered', (priorities) => {
        handlersRef.current.onQueueReordered?.(priorities);
      });

      onJson<Job>('job_updated', (data) => {
        handlersRef.current.onJobUpdated?.(data);
      });

      onJson<JobProgressEvent>('job_progress', (data) => {
        handlersRef.current.onJobProgress?.(data);
      });

      es.addEventListener('resync', () => {
        handlersRef.current.onReconnect?.();
      });

      es.onerror = () => {
        setConnected(false);
        es?.close();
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
