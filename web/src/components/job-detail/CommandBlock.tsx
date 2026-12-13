import { Copy } from 'lucide-react';
import { useI18n } from '../../i18n';
import { formatCommand } from '../../jobConfig';
import { Button } from '../ui/button';
import { errMessage, useFeedback } from '../ui/feedback';
import { Hint } from '../ui/tooltip';

export function CommandBlock({ command }: { command: string[] }) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const text = formatCommand(command);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      feedback.success(t.jobDetail.copied);
    } catch (error) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(error)}`);
    }
  }
  return (
    <div className="relative rounded-lg border border-[var(--border-hairline)] bg-[var(--code-bg)] p-2.5 pr-10">
      <pre className="max-h-48 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere] font-mono text-[11px] leading-relaxed">
        {text}
      </pre>
      <Hint text={t.jobDetail.copyCommand}>
        <Button size="icon-sm" variant="ghost" aria-label={t.jobDetail.copyCommand} disabled={!navigator.clipboard}
          onClick={copy} className="absolute right-1 top-1">
          <Copy className="size-3.5" />
        </Button>
      </Hint>
    </div>
  );
}
