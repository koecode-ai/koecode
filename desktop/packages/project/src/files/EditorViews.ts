/*
 * The Files tabs on screen, by `SessionRef`, for `editor.state`: a tab registers while it is mounted (a tab
 * that does not show is unmounted) and says what its editor shows. The Mac's `EditorStateRegistry`.
 */
import { type ClientStore, type EngineStore, type SessionRef, refKey } from "@koe/state";
import type { MonacoEditorState } from "../monaco/MonacoBridge";

/** What a Files tab on screen shows. */
export interface EditorView {
  /** The session's folder, absolute. */
  readonly root: string;
  /**
   * The active file and, when it is a text file in Monaco and the page is ready, the editor's cursor, selection and
   * language (`state`; else only `language`, the file's own when it is text). Undefined when no file is open.
   */
  shown(): Promise<{ path: string; language?: string | undefined; state?: MonacoEditorState | undefined } | undefined>;
}

interface Registered {
  readonly engineId: string;
  readonly view: EditorView;
}

export class EditorViews {
  private readonly views = new Map<string, Registered>();

  constructor(client: ClientStore) {
    client.engineStores.subscribe((stores) => this.forgetGone(stores));
  }

  /** `ref`'s tab shows `view` until the function returned runs. */
  register(ref: SessionRef, view: EditorView): () => void {
    const key = refKey(ref);
    const registered = { engineId: ref.engineId, view };
    this.views.set(key, registered);
    return () => {
      if (this.views.get(key) === registered) this.views.delete(key);
    };
  }

  /** `ref`'s tab on screen; undefined when it does not show. */
  view(ref: SessionRef): EditorView | undefined {
    return this.views.get(refKey(ref))?.view;
  }

  /** How many tabs are registered (the tests'). */
  get size(): number {
    return this.views.size;
  }

  private forgetGone(stores: readonly EngineStore[]): void {
    const engines = new Set(stores.map((store) => store.engineId));
    for (const [key, registered] of [...this.views]) if (!engines.has(registered.engineId)) this.views.delete(key);
  }
}

const byClient = new WeakMap<ClientStore, EditorViews>();

/** The Files tabs on screen of the app whose state is `client`. */
export function editorViewsOf(client: ClientStore): EditorViews {
  let views = byClient.get(client);
  if (views === undefined) {
    views = new EditorViews(client);
    byClient.set(client, views);
  }
  return views;
}
