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

      es.addEventListener('settings_updated', (e) => {
        const settings: SystemSettings = JSON.parse((e as MessageEvent).data);
        handlersRef.current.onSettingsUpdated(settings);
      });

      es.addEventListener('notifiers_changed', () => handlersRef.current.onNotifiersChanged());

      es.addEventListener('node_updated', (e) => {
        try {
          const data = JSON.parse((e as MessageEvent).data) as Node;
          handlersRef.current.onNodeUpdated?.(data);
        } catch {
          // ignore malformed payload
        }
      });

      es.addEventListener('batches_archived', (e) => {
        try {
          const ids = JSON.parse((e as MessageEvent).data);
          if (Array.isArray(ids)) handlersRef.current.onBatchesArchived?.(ids);
        } catch {
          // Ignore malformed events.
        }
      });

      es.addEventListener('batch_updated', (e) => {
        try {
          const data = JSON.parse((e as MessageEvent).data) as Batch;
          handlersRef.current.onBatchUpdated?.(data);
        } catch {
          // ignore
        }
      });

      es.addEventListener('batch_deleted', (e) => {
        try {
          const { id } = JSON.parse((e as MessageEvent).data);
          if (typeof id === 'string') handlersRef.current.onBatchDeleted?.(id);
        } catch {
          // Ignore malformed events.
        }
      });

      es.addEventListener('queue_reordered', (e) => {
        handlersRef.current.onQueueReordered?.(JSON.parse(e.data));
      });

      es.addEventListener('job_updated', (e) => {
        try {
          const data = JSON.parse((e as MessageEvent).data) as Job;
          handlersRef.current.onJobUpdated?.(data);
        } catch {
          // ignore
        }
      });

      es.addEventListener('job_progress', (e) => {
        try {
          const data = JSON.parse((e as MessageEvent).data) as JobProgressEvent;
          handlersRef.current.onJobProgress?.(data);
        } catch {
          // ignore
        }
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
