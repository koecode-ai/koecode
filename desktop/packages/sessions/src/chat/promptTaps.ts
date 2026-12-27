import { Emitter } from "@koe/koewire-client";
import type { SessionRef } from "@koe/state";
import { perDispatcher } from "./barState";

/** An answer given on a card (the chat's or the inbox's), which the card itself sends. */
export interface PromptTap {
  readonly ref: SessionRef;
  /** The prompt shown on the card (`PendingPermission.request_id`). */
  readonly requestId: string;
  /** Whether the engine took the answer, once it is known. */
  readonly taken: Promise<boolean>;
  readonly answer: { readonly kind: "permission"; readonly granted: boolean } | { readonly kind: "question"; readonly questionIndex: number };
}

/** The answers tapped in the app whose dispatcher is `dispatcher`, as they are sent: voice stops waiting for them, and asks again those not {@link PromptTap.taken}. */
export const promptTaps = perDispatcher(() => new Emitter<PromptTap>());
