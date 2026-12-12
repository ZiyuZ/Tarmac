import { useEffect, useRef, useState, type PointerEvent } from 'react';

// Mouse previews should neither move focus nor close while crossing the gap.
// Click, touch and keyboard activation keep the panel open until dismissed.
export function usePreviewPopover() {
  const [mode, setMode] = useState<'closed' | 'preview' | 'open'>('closed');
  const returnFocus = useRef(false);
  const timer = useRef<number>(undefined);
  const cancel = () => window.clearTimeout(timer.current);
  useEffect(() => cancel, []);
  const close = () => {
    cancel();
    setMode('closed');
  };
  const onPointerLeave = (event: PointerEvent) => {
    cancel();
    if (event.pointerType === 'mouse' && mode === 'preview') {
      timer.current = window.setTimeout(close, 160);
    }
  };
  return {
    close,
    root: {
      open: mode !== 'closed',
      onOpenChange(open: boolean) {
        cancel();
        setMode(open ? 'open' : 'closed');
      },
    },
    trigger: {
      onPointerEnter(event: PointerEvent) {
        if (event.pointerType !== 'mouse') return;
        cancel();
        if (mode === 'closed') timer.current = window.setTimeout(() => setMode('preview'), 160);
      },
      onPointerLeave,
      onClick(event: React.MouseEvent) {
        if (mode !== 'preview') return;
        event.preventDefault();
        setMode('open');
      },
    },
    panel: {
      onPointerEnter: cancel,
      onPointerLeave,
      onOpenAutoFocus(event: Event) {
        returnFocus.current = mode !== 'preview';
        if (!returnFocus.current) event.preventDefault();
      },
      onCloseAutoFocus(event: Event) {
        if (!returnFocus.current) event.preventDefault();
      },
    },
  };
}
