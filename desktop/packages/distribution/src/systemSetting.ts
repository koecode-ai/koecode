import { useCallback, useEffect, useState } from "react";
import type { Change } from "./distribution";

/** A switch over a setting of the system (linger, the autostart entry): what it is, and changing it. */
export interface SystemSetting<T> {
  /** As the system says it; null until read. */
  readonly state: T | null;
  /** A change is under way. */
  readonly busy: boolean;
  /** The system did not make the last change (English, as the crate said it); null otherwise. */
  readonly error: string | null;
  set(enabled: boolean): void;
}

/**
 * Reads a system setting when shown, so the switch says what the system has (also after a change made elsewhere),
 * and changes it. After a change the switch shows the state the system reads back: when the system refused, the
 * switch is back where it was and `error` says why.
 */
export function useSystemSetting<T>(read: () => Promise<T>, write: (enabled: boolean) => Promise<Change<T>>): SystemSetting<T> {
  const [state, setState] = useState<T | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    void read().then((now) => {
      if (live) setState(now);
    });
    return () => {
      live = false;
    };
  }, [read]);

  const set = useCallback(
    (enabled: boolean) => {
      setBusy(true);
      setError(null);
      void write(enabled)
        .then((change) => {
          setState(change.state);
          setError(change.error ?? null);
        })
        .finally(() => setBusy(false));
    },
    [write],
  );

  return { state, busy, error, set };
}
