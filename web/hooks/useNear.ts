import { useEffect, useState, type RefObject } from "react";

/** Whether an element is on screen or about to be, so that a long page reads only what is looked at. */
export function useNear(ref: RefObject<HTMLElement | null>): boolean {
  const [near, setNear] = useState(false);

  useEffect(() => {
    const element = ref.current;

    if (!element) {
      return;
    }

    const observer = new IntersectionObserver(
      ([entry]) => setNear(Boolean(entry?.isIntersecting)),
      { rootMargin: "600px" },
    );

    observer.observe(element);

    return () => observer.disconnect();
  }, [ref]);

  return near;
}
