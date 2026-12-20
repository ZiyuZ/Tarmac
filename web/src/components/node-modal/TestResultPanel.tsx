import { Check } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import type { NodeTestResult } from '../../types';
import { Alert } from '../ui/alert';

export function TestResultPanel({ testResult }: { testResult: NodeTestResult }) {
  const { t } = useI18n();
  return (
    <Alert tone={testResult.ok ? 'success' : 'danger'} className="flex items-center gap-2">
      {testResult.ok ? (
        <>
          <Check className="h-3.5 w-3.5 shrink-0" />
          <span className="font-mono tabular-nums">
            {testResult.resolved_ssh ? `${testResult.resolved_ssh} · ` : ''}
            {interpolate(t.nodes.testOk, {
              arch: testResult.arch ?? 'unknown',
              gpus: testResult.gpu_count ?? 0,
              disk: (testResult.disk_free_gb ?? 0).toFixed(1),
              ms: testResult.latency_ms ?? 0,
            })}
          </span>
        </>
      ) : (
        <span className="font-mono">{testResult.error || 'Connection failed'}</span>
      )}
    </Alert>
  );
}
