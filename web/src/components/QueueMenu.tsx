import {
  Archive, ArchiveRestore, ArrowDownToLine, ArrowDownUp, ArrowUpToLine, Ban, BarChart3,
  Copy, ListStart, Pause, Play, RotateCcw, Settings2, Trash2,
} from 'lucide-react';
import { useI18n } from '../i18n';
import { ActionMenu, ActionMenuItem, ActionSeparator } from './ui/ActionMenu';

type Move = (action: 'front' | 'back', scope?: 'batch') => void;

type QueueMenuProps = { disabled: boolean } & (
  | { target: 'job'; canMoveWithinBatch: boolean; onMove: Move }
  | {
      target: 'batch';
      paused: boolean;
      canSchedule?: boolean;
      onTogglePause?: () => void;
      onMove?: Move;
      onCompare?: () => void;
      onConfig?: () => void;
      onCopyName?: () => void;
      onArchive?: () => void;
      onUnarchive?: () => void;
      onCancelBatch?: () => void;
      onPurge?: () => void;
      purgePending?: boolean;
      purgeLabel?: string;
    }
);

export function QueueMoves({ batch, canMoveWithinBatch, disabled, onMove }: {
  batch?: boolean;
  canMoveWithinBatch?: boolean;
  disabled: boolean;
  onMove: Move;
}) {
  const { t } = useI18n();
  return (
    <>
      {canMoveWithinBatch && (
        <ActionMenuItem icon={ListStart} disabled={disabled} onClick={() => onMove('front', 'batch')}>
          {t.batches.firstInBatch}
        </ActionMenuItem>
      )}
      <ActionMenuItem icon={ArrowUpToLine} disabled={disabled} onClick={() => onMove('front')}>
        {batch ? t.batches.batchFront : t.batches.queueFront}
      </ActionMenuItem>
      <ActionMenuItem icon={ArrowDownToLine} disabled={disabled} onClick={() => onMove('back')}>
        {batch ? t.batches.batchBack : t.batches.queueBack}
      </ActionMenuItem>
    </>
  );
}

export function QueueMenu(props: QueueMenuProps) {
  const { t } = useI18n();
  const { disabled, onMove } = props;
  const batch = props.target === 'batch';
  const hasSchedule = batch && props.canSchedule && (props.onTogglePause || onMove);
  const hasLifecycle = batch && (props.onArchive || props.onUnarchive || props.onCancelBatch || props.onPurge);

  return (
    <ActionMenu
      label={batch ? t.batches.moreActions : t.batches.reorderJob}
      icon={batch ? undefined : ArrowDownUp}
      disabled={disabled}
    >
      {(close) => {
        const select = (fn: () => void) => () => {
          close();
          fn();
        };
        return (
          <>
            {batch && props.onCompare && (
              <ActionMenuItem icon={BarChart3} className="sm:hidden" aria-haspopup="dialog"
                disabled={disabled} onClick={select(props.onCompare)}>
                {t.batches.compareTooltip}
              </ActionMenuItem>
            )}
            {batch && props.onConfig && (
              <ActionMenuItem icon={Settings2} aria-haspopup="dialog" disabled={disabled} onClick={select(props.onConfig)}>
                {t.batches.configTitle}
              </ActionMenuItem>
            )}
            {batch && props.onCopyName && (
              <ActionMenuItem icon={Copy} disabled={disabled} onClick={select(props.onCopyName)}>
                {t.batches.copyName}
              </ActionMenuItem>
            )}
            {hasSchedule && (props.onConfig || props.onCopyName) && <ActionSeparator />}
            {hasSchedule && props.onTogglePause && (
              <ActionMenuItem
                icon={props.paused ? Play : Pause}
                aria-label={props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
                disabled={disabled}
                onClick={select(props.onTogglePause)}
              >
                <span>
                  {props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
                  <span className="mt-0.5 block text-[11px] font-normal text-[var(--text-muted)]">
                    {props.paused ? t.batches.resumeBatchHint : t.batches.pauseBatchHint}
                  </span>
                </span>
              </ActionMenuItem>
            )}
            {onMove && (!batch || props.canSchedule) && (
              <QueueMoves
                batch={batch}
                canMoveWithinBatch={!batch && props.canMoveWithinBatch}
                disabled={disabled}
                onMove={(action, scope) => {
                  close();
                  onMove(action, scope);
                }}
              />
            )}
            {hasLifecycle && <ActionSeparator />}
            {batch && props.onUnarchive && (
              <ActionMenuItem icon={ArchiveRestore} disabled={disabled} onClick={select(props.onUnarchive)}>
                {t.batches.unarchiveTooltip}
              </ActionMenuItem>
            )}
            {batch && props.onArchive && (
              <ActionMenuItem icon={Archive} disabled={disabled} onClick={select(props.onArchive)}>
                {t.batches.archiveTooltip}
              </ActionMenuItem>
            )}
            {batch && props.onCancelBatch && (
              <ActionMenuItem icon={Ban} danger aria-haspopup="dialog" disabled={disabled} onClick={select(props.onCancelBatch)}>
                {t.batches.cancelBatch}
              </ActionMenuItem>
            )}
            {batch && props.onPurge && (
              <ActionMenuItem icon={props.purgePending ? RotateCcw : Trash2} danger disabled={disabled} onClick={select(props.onPurge)}>
                {props.purgeLabel || t.purge.remove}
              </ActionMenuItem>
            )}
          </>
        );
      }}
    </ActionMenu>
  );
}
