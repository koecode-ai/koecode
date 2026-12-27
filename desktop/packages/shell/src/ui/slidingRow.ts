/*
 * A row that slides sideways in its place when it does not fit, without a scrollbar: the tabs of a `TabStrip` and the
 * processes of the project bar (the Mac's `SlidingRow`). A finger and a trackpad slide it as any scroller; here a
 * mouse's wheel, which only turns up and down, slides it too, and `data-more` says which ends have more of the row
 * behind them, which `.koe-ui-sliding-row` fades out.
 */
import { type RefObject, useEffect, useLayoutEffect } from "react";
import "./slidingRow.css";

/** The ends of `row` with more of it behind them, as `data-more` says them: "", "start", "end" or "start end". */
function moreOf(row: HTMLElement): string {
  // A pixel of slack: the scroll position of a zoomed window has fractions.
  const start = row.scrollLeft > 1;
  const end = row.scrollLeft + row.clientWidth < row.scrollWidth - 1;
  return [start ? "start" : "", end ? "end" : ""].filter((side) => side !== "").join(" ");
}

/** Makes the element of `ref`, which has the class `koe-ui-sliding-row`, such a row. */
export function useSlidingRow(ref: RefObject<HTMLElement | null>): void {
  // After every render: what the row holds may have changed.
  useLayoutEffect(() => {
    if (ref.current !== null) ref.current.dataset["more"] = moreOf(ref.current);
  });

  useEffect(() => {
    const row = ref.current;
    if (row === null) return undefined;
    const measure = () => {
      row.dataset["more"] = moreOf(row);
    };
    const onWheel = (event: WheelEvent) => {
      if (event.ctrlKey || event.deltaX !== 0 || event.deltaY === 0 || row.scrollWidth <= row.clientWidth) return;
      event.preventDefault();
      row.scrollLeft += event.deltaY;
    };
    row.addEventListener("scroll", measure, { passive: true });
    // Not passive, which React's `onWheel` is: the turn must not scroll what is under the row too.
    row.addEventListener("wheel", onWheel, { passive: false });
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(measure);
    observer?.observe(row);
    return () => {
      row.removeEventListener("scroll", measure);
      row.removeEventListener("wheel", onWheel);
      observer?.disconnect();
    };
  }, [ref]);
}
