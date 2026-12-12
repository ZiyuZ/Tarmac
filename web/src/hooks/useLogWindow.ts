import { useLayoutEffect, useMemo, useReducer, useRef, useState } from 'react';
import { ESTIMATED_HEIGHT, LogHeights, logWindow } from '../logViewer';

// Only mounted records are measured. Keep the first visible block at its
// previous position when overscan reveals a taller block above the viewport.
export function useLogWindow(
  count: number,
  layout: string,
  auto: boolean,
  stop: () => void,
  activeLine: number,
  search: string,
  loading: boolean,
) {
  const container = useRef<HTMLDivElement>(null);
  const slice = useRef<HTMLDivElement>(null);
  const [viewport, setViewport] = useState({ width: 0, height: 0 });
  const [scrollTop, setScrollTop] = useState(0);
  const [, remeasure] = useReducer((v) => v + 1, 0);
  const sizes = useMemo(() => new LogHeights(), [layout, viewport.width]);
  const view = logWindow(count, viewport.height, auto ? Infinity : scrollTop, sizes);
  const { anchor, first, last, logicalTop, physicalTop, scale } = view;
  const seeking = useRef(false);
  const lastTop = useRef(0);

  useLayoutEffect(() => {
    const el = container.current!;
    const observer = new ResizeObserver(() => {
      setViewport({ width: el.clientWidth, height: el.clientHeight });
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const records = slice.current;
    if (!records) return;
    const observer = new ResizeObserver(() => remeasure());
    observer.observe(records);
    return () => observer.disconnect();
  }, [loading, !!count]);

  useLayoutEffect(() => {
    seeking.current = !auto && activeLine >= 0;
  }, [search, activeLine, auto, sizes]);

  useLayoutEffect(() => {
    const el = container.current!;
    const records = slice.current;
    if (!records || !viewport.height) return;
    const before = sizes.offset(anchor);
    let resized = false;
    for (let i = 0; i < records.children.length; i++) {
      const height = records.children[i].getBoundingClientRect().height;
      if (height > 0 && sizes.measure(first + i, height)) resized = true;
    }
    if (resized) {
      const next = logWindow(count, viewport.height, 0, sizes);
      if (!auto) setScrollTop((logicalTop + sizes.offset(anchor) - before) / next.scale);
      remeasure();
      return;
    }

    // Seek to the record first. Once mounted, locate the actual match even
    // if the record alone spans several screens.
    let target = physicalTop;
    if (seeking.current) {
      const mark = records.querySelector('mark[aria-current]');
      if (mark) {
        const markTop = mark.getBoundingClientRect().top - records.getBoundingClientRect().top;
        target = (sizes.offset(first) + markTop - viewport.height / 2) / scale;
        seeking.current = false;
      } else if (activeLine < first || activeLine >= last) {
        target = (sizes.offset(activeLine) - viewport.height / 2) / scale;
      }
    }
    el.scrollTop = target;
    lastTop.current = el.scrollTop;
    if (scrollTop !== el.scrollTop) setScrollTop(el.scrollTop);
  });

  const onScroll = () => {
    const el = container.current!;
    if (el.scrollTop === lastTop.current) return;
    if (
      el.scrollTop < lastTop.current &&
      el.scrollHeight - el.clientHeight - el.scrollTop > ESTIMATED_HEIGHT
    )
      stop();
    lastTop.current = el.scrollTop;
    setScrollTop(el.scrollTop);
  };
  return { container, slice, onScroll, view };
}
