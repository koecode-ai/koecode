import type { RpcErrorCode, Text } from "@koecode/koewire";
import type { ActionResult } from "./ClientDispatcher";

/** Why an action was not done. */
export type ActionProblem =
  /** This connection may not call it, or the engine did not announce the capability it needs. */
  | { readonly kind: "unavailable" }
  /** The engine is not connected: nothing was sent. */
  | { readonly kind: "not_connected" }
  /**
   * The engine refused it, with its `code` and, when it gave one, its reason as a text a person reads (`detail`); or it
   * did not answer in time or the connection dropped on the way, without a code. The engine's English `message` is only
   * for logs.
   */
  | { readonly kind: "failed"; readonly code?: RpcErrorCode; readonly detail?: Text };

/** Why `result` was not done; null when it was. */
export function actionProblem(result: ActionResult<unknown>): ActionProblem | null {
  switch (result.kind) {
    case "done":
      return null;
    case "unavailable":
    case "not_connected":
      return { kind: result.kind };
    case "failed": {
      const { code, error } = result.error;
      return { kind: "failed", ...(code === undefined ? {} : { code }), ...(error?.detail === undefined ? {} : { detail: error.detail }) };
    }
  }
}
