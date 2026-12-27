/** Where the connection code logs: an event name and its fields (never a secret: no token, no PIN). */
export type ConnectionLogger = (event: string, fields?: Readonly<Record<string, unknown>>) => void;

/** Logs nothing. */
export const NO_LOGGER: ConnectionLogger = () => {};

/**
 * Monotonic milliseconds: the default clock of whatever measures time spans (the outbox's time to live,
 * how long a connection lasted). Not a date; the tests pass their own clock instead.
 */
export function monotonicMs(): number {
  return performance.now();
}
