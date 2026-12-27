import { ScreenHeader } from "@koe/shell";
import { type CanCall, type ClientState, type SessionRef, isKoe } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { KNOWLEDGE_GUIDE_PAGE } from "../common/guidePages";
import { KnowledgeBrowser } from "./KnowledgeBrowser";
import { KnowledgeScopeRef } from "./KnowledgeList";

/**
 * Koe's Conocimiento tab (the Mac's `KnowledgeGlobalHeader` over a
 * `KnowledgeBrowserView` of the global scope): the global knowledge base of the session's engine, with the
 * same reader and editor as the Contexto tab. Another engine's Koe shows that engine's entries.
 */
export function KnowledgeTab({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  return (
    <div className="koe-knowledge-tab">
      <ScreenHeader icon="books.vertical" title={t("knowledge_global_title")} subtitle={t("knowledge_global_explanation")} guidePage={KNOWLEDGE_GUIDE_PAGE} />
      <KnowledgeBrowser engineId={sessionRef.engineId} scope={KnowledgeScopeRef.GLOBAL} />
    </div>
  );
}

/**
 * The state of each running app, by its `canCall` (the same function the tab bar passes to `available`):
 * the tab is only on Koe's session, and the registry of tabs tells `available` no more than the ref.
 */
const appStates = new WeakMap<CanCall, { readonly value: ClientState }>();

/** Registers a running app's state for {@link knowledgeTabAvailable}; what it returns forgets it. */
export function followKnowledgeTab(canCall: CanCall, state: { readonly value: ClientState }): () => void {
  appStates.set(canCall, state);
  return () => appStates.delete(canCall);
}

/** Only on the session of Koe (`role` orchestrator) of an engine that can list its knowledge. */
export function knowledgeTabAvailable({ ref, canCall }: { ref: SessionRef; canCall: CanCall }): boolean {
  const session = appStates.get(canCall)?.value.session(ref);
  return session !== undefined && isKoe(session) && canCall(ref.engineId, RpcMethods.KnowledgeList.name);
}
