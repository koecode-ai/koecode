/*
 * The app's one account, handed over once by the boot with `bindAccount`, for the screens,
 * and its notice of engines out of view, with `bindHiddenEnginesNotice`.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import { useStateValue } from "@koe/shell";
import type { Account } from "./Account";
import type { HiddenEnginesNotice } from "./HiddenEnginesNotice";

const bound = new StateValue<Account | null>(null);

/** The account the screens show, until the function returned unbinds it. */
export function bindAccount(account: Account): () => void {
  bound.set(account);
  return () => {
    if (bound.value === account) bound.set(null);
  };
}

/** The bound account, outside React. */
export const boundAccount: ReadonlyState<Account | null> = bound;

/** The bound account, for a component; null while none is bound. */
export function useAccount(): Account | null {
  return useStateValue(bound);
}

const boundNotice = new StateValue<HiddenEnginesNotice | null>(null);

/** The notice of engines out of view the screens show, until the function returned unbinds it. */
export function bindHiddenEnginesNotice(notice: HiddenEnginesNotice): () => void {
  boundNotice.set(notice);
  return () => {
    if (boundNotice.value === notice) boundNotice.set(null);
  };
}

/** The bound notice of engines out of view, for a component; null while none is bound. */
export function useHiddenEnginesNotice(): HiddenEnginesNotice | null {
  return useStateValue(boundNotice);
}
