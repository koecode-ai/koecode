/*
 * The fixed time of the screenshot harness. No imports, so the runner (Node) and the page (the browser) both read it:
 * the runner fixes the page's clock to it, the sample world dates everything from it and the fake engine answers it.
 */

/** Saturday 14 March 2026, 10:30 UTC. */
export const SAMPLE_NOW = Date.UTC(2026, 2, 14, 10, 30, 0);

/** `minutes` before {@link SAMPLE_NOW}. */
export function minutesAgo(minutes: number): number {
  return SAMPLE_NOW - minutes * 60_000;
}
