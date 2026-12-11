import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { Job } from '../../types';
import { processLogLines } from '../../utils';
import { Alert } from '../ui/alert';
import { Button } from '../ui/button';

export type LogLevelFilter = 'all' | 'warn' | 'error';

const ERROR_LOG_RE = /\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b/;
const WARN_LOG_RE = /\b(?:WARN|WARNING)\b/i;

interface LogsPanelProps {
  job: Job;
  rawLogs: string;
  logError: string;
  levelFilter: LogLevelFilter;
}

export function LogsPanel({ job, rawLogs, logError, levelFilter }: LogsPanelProps) {
  const { t } = useI18n();
  const [autoScroll, setAutoScroll] = useState(true);
  const logContainerRef = useRef<HTMLDivElement>(null);

  const logLines = useMemo(() => processLogLines(rawLogs), [rawLogs]);

  const filteredLogLines = useMemo(() => {
    if (levelFilter === 'all') return logLines;
    return logLines.filter((line) => {
      if (ERROR_LOG_RE.test(line)) return true;
      if (levelFilter === 'warn' && WARN_LOG_RE.test(line)) return true;
      return false;
    });
  }, [logLines, levelFilter]);

  useEffect(() => {
    if (autoScroll && logContainerRef.current) {
      logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight;
    }
  }, [filteredLogLines, autoScroll]);

  const handleLogScroll = () => {
    const el = logContainerRef.current;
    if (!el) return;
    setAutoScroll(el.scrollHeight - el.scrollTop - el.clientHeight < 28);
  };

  return (
          <div className="relative flex min-h-0 flex-1 flex-col">
            {logError && (
              <Alert tone="danger" className="mb-2 shrink-0">
                {logError}
              </Alert>
            )}
            <div
              ref={logContainerRef}
              onScroll={handleLogScroll}
              className="min-h-0 flex-1 overflow-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--log-bg)] p-3 font-mono text-[11.5px] leading-5 text-[var(--text-primary)]"
            >
              {logLines.length === 0 || (logLines.length === 1 && logLines[0] === '') ? (
                <span className="text-[var(--text-muted)]">
                  {job.execution_id ? t.jobDetail.waitingLogs : t.jobDetail.notStartedLogs}
                </span>
              ) : filteredLogLines.length === 0 ? (
                <span className="text-[var(--text-muted)]">{t.jobDetail.noMatchingLogs}</span>
              ) : (
                filteredLogLines.map((line, i) => (
                  <div key={i} className="whitespace-pre-wrap break-all">
                    {line || '\u00A0'}
                  </div>
                ))
              )}
            </div>
            {!autoScroll && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setAutoScroll(true);
                  if (logContainerRef.current) {
                    logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight;
                  }
                }}
                className="absolute bottom-3 right-4 rounded-full shadow-md"
              >
                <ArrowDown className="h-3 w-3" />
                {t.jobDetail.resumeAutoScroll}
              </Button>
            )}
          </div>
  );
}
