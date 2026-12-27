import { useCallback, useSyncExternalStore } from "react";
import type { ReadonlyState } from "../state/StateValue";

/** The current value of one of voice mode's states; the component paints again when it changes. */
export function useVoiceState<T>(state: ReadonlyState<T>): T {
  const subscribe = useCallback((changed: () => void) => state.subscribe(changed), [state]);
  const read = useCallback(() => state.value, [state]);
  return useSyncExternalStore(subscribe, read, read);
}
