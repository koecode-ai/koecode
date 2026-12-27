import { type RefObject, useCallback, useLayoutEffect, useState } from "react";

/**
 * What `choose` says of the element's width, in px: again as it changes, and painting again only when its answer does.
 * Measured with a ResizeObserver; an element not laid out yet has width 0. `choose` is a stable function that gives a
 * plain value.
 */
export function useByWidth<T extends string | number | boolean>(ref: RefObject<HTMLElement | null>, choose: (width: number) => T): T {
  const [chosen, setChosen] = useState<T>(() => choose(0));
  useLayoutEffect(() => {
    const element = ref.current;
    if (element === null) return undefined;
    const measure = (width: number) => setChosen(choose(width));
    measure(element.getBoundingClientRect().width);
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver((entries) => {
      const last = entries[entries.length - 1];
      if (last !== undefined) measure(last.contentRect.width);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [ref, choose]);
  return chosen;
}

/** Whether the element is narrower than `limit`; one not laid out yet counts as wide. */
export function useNarrow(ref: RefObject<HTMLElement | null>, limit: number): boolean {
  return useByWidth(
    ref,
    useCallback((width: number) => width > 0 && width < limit, [limit]),
  );
}
