import { useCallback, useLayoutEffect, useRef, useState } from "react";

// PINNED_SLACK is how near the end still counts as reading the end.
const PINNED_SLACK = 24;

// usePinnedScroll keeps a scroller at its end as content arrives, the way a
// terminal does, unless the reader has scrolled up; content is what arrives.
export function usePinnedScroll<T extends HTMLElement, C>(content: C) {
  const ref = useRef<T>(null);
  const pinned = useRef(true);
  const [away, setAway] = useState(false);
  useLayoutEffect(() => {
    const element = ref.current;

    if (!element) {
      return;
    }

    const resize = new ResizeObserver(() => {
      if (pinned.current) {
        element.scrollTop = element.scrollHeight;
      }
    });

    resize.observe(element);

    return () => resize.disconnect();
  }, []);
  useLayoutEffect(() => {
    const element = ref.current;

    if (element && pinned.current) {
      element.scrollTop = element.scrollHeight;
    }
  }, [content]);

  const onScroll = useCallback(() => {
    const element = ref.current;

    if (element) {
      pinned.current =
        element.scrollHeight - element.scrollTop - element.clientHeight <
        PINNED_SLACK;
      setAway(!pinned.current);
    }
  }, []);

  const jumpTo = useCallback(
    (top: number) => {
      ref.current?.scrollTo({ top });
      // A content layout effect can run before the browser dispatches scroll.
      onScroll();
    },
    [onScroll],
  );

  return {
    ref,
    away,
    onScroll,
    jumpTo,
    toEnd: () => {
      pinned.current = true;
      setAway(false);
      ref.current?.scrollTo({ top: ref.current.scrollHeight });
    },
  };
}
