import { RpcMethods } from "@koecode/koewire";

export type { MethodRef } from "@koe/koewire-client";

/**
 * The actions of sessions, chat, permissions and questions, each named as the user sees it and bound to
 * the KoeWire method it calls (Android's `HostAction`). No table of capabilities is written here: the
 * capability a method needs is its descriptor's (`x-capability`, generated in koewire), and any other
 * method a screen calls is asked by its own descriptor (`state.offers(RpcMethods.TaskList)`).
 */
export const HostAction = {
  /** Write to the session (`session.send`). */
  Send: RpcMethods.SessionSend,
  /** Stop the turn in progress. */
  Cancel: RpcMethods.SessionCancel,
  /** Allow, allow always or deny a tool. */
  AnswerPermission: RpcMethods.PermissionAnswer,
  /** Choose an option of an `AskUserQuestion`. */
  AnswerQuestion: RpcMethods.QuestionAnswer,
  /** A new session in a project. */
  Create: RpcMethods.SessionCreate,
  /** Stop the agent (the session stays). */
  Close: RpcMethods.SessionClose,
  /** Restart with an empty context. */
  Clear: RpcMethods.SessionClear,
  /** Delete the session. */
  Delete: RpcMethods.SessionDelete,
  /** Mark the answer as read (out of «Lo que te espera»). */
  Dismiss: RpcMethods.SessionDismiss,
  /** Start a stopped session's agent. */
  Start: RpcMethods.SessionStart,
} as const;
