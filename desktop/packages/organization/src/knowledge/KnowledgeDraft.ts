import { StateValue } from "@koe/koewire-client";
import type { KnowledgeEntry, KnowledgeKind, KnowledgeSaveParams } from "@koecode/koewire";
import { KnowledgeScopeRef } from "./KnowledgeList";
import { CreationId } from "@koe/state";

/** The kinds «Añadir» offers, in the Mac's order (`KnowledgeKind.allCases`). */
export const KNOWLEDGE_KINDS: readonly KnowledgeKind[] = ["procedure", "note"];

/** The most characters a slug keeps (the engine's and the Mac's `maxSlugLength`). */
export const MAX_SLUG_LENGTH = 64;

/** «Publicar una versión» → «publicar-una-version»: the Mac's `KnowledgeEntry.slug(from:)`, as the engine does it. */
export function slugFrom(text: string): string {
  return text
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, MAX_SLUG_LENGTH)
    .replace(/-+$/g, "");
}

/** The editor's fields (the Mac's `KnowledgeEntryFields`): the tags as typed, separated by commas. */
export interface KnowledgeFields {
  readonly kind: KnowledgeKind;
  readonly title: string;
  readonly summary: string;
  readonly tags: string;
  readonly slug: string;
  readonly body: string;
}

export const KnowledgeFields = {
  empty(kind: KnowledgeKind): KnowledgeFields {
    return { kind, title: "", summary: "", tags: "", slug: "", body: "" };
  },

  of(entry: KnowledgeEntry, body: string): KnowledgeFields {
    return { kind: entry.kind, title: entry.title, summary: entry.description, tags: entry.tags.join(", "), slug: entry.slug, body };
  },

  /** The typed tags: trimmed, the empty ones dropped. */
  tagList(fields: KnowledgeFields): string[] {
    return fields.tags
      .split(",")
      .map((tag) => tag.trim())
      .filter((tag) => tag !== "");
  },

  /** The slug the entry will get: the typed one, or the one the title gives. */
  effectiveSlug(fields: KnowledgeFields): string {
    const typed = fields.slug.trim();
    return slugFrom(typed === "" ? fields.title : typed);
  },

  same(a: KnowledgeFields, b: KnowledgeFields): boolean {
    return a.kind === b.kind && a.title === b.title && a.summary === b.summary && a.tags === b.tags && a.slug === b.slug && a.body === b.body;
  },
};

/**
 * The open editor of one entry (the Mac's `KnowledgeEntryDraft`): what is typed, what it started from, and
 * the entry's `updatedAt` then. Kept outside the tab ({@link knowledgeBrowser}) so it survives a change of
 * tab or of session while the app runs.
 */
export interface KnowledgeEntryDraft {
  /** Null while creating. */
  readonly entryId: string | null;
  readonly fields: KnowledgeFields;
  readonly original: KnowledgeFields;
  /** The entry's `updatedAt` when editing began: a later one means an agent or another device saved it. */
  readonly baseUpdatedAt: number | null;
}

export const KnowledgeEntryDraft = {
  newOf(kind: KnowledgeKind): KnowledgeEntryDraft {
    const fields = KnowledgeFields.empty(kind);
    return { entryId: null, fields, original: fields, baseUpdatedAt: null };
  },

  /** The draft of `entry` as stored (also «Usar la nueva»: starting over from the stored version). */
  of(entry: KnowledgeEntry, body: string): KnowledgeEntryDraft {
    const fields = KnowledgeFields.of(entry, body);
    return { entryId: entry.id, fields, original: fields, baseUpdatedAt: entry.updatedAt };
  },

  hasChanges(draft: KnowledgeEntryDraft): boolean {
    return !KnowledgeFields.same(draft.fields, draft.original);
  },

  /** A title and a description always; a new entry also its body; an existing one, a change. */
  canSave(draft: KnowledgeEntryDraft): boolean {
    if (draft.fields.title.trim() === "" || draft.fields.summary.trim() === "") return false;
    if (draft.entryId === null) return draft.fields.body.trim() !== "";
    return KnowledgeEntryDraft.hasChanges(draft);
  },

  /** Whether the stored entry changed since editing began. */
  isStale(draft: KnowledgeEntryDraft, entry: Pick<KnowledgeEntry, "updatedAt"> | undefined): boolean {
    if (draft.entryId === null || entry === undefined) return false;
    return entry.updatedAt !== draft.baseUpdatedAt;
  },

  /**
   * `knowledge.save` for `draft` in `scope`: kind, title, description and tags always; the slug only
   * when typed and changed; the body when new or changed (the Mac's `KnowledgeEntryDraft.edit`). A new entry goes
   * with its id of `ids`, the editor's.
   */
  saveParams(draft: KnowledgeEntryDraft, scope: KnowledgeScopeRef, ids: CreationId = new CreationId()): KnowledgeSaveParams {
    const { fields, original } = draft;
    const slug = fields.slug.trim();
    const sendsBody = draft.entryId === null || fields.body !== original.body;
    return {
      ...KnowledgeScopeRef.params(scope),
      ...(draft.entryId === null ? { id: ids.for([scope, fields]) } : { entryId: draft.entryId }),
      kind: fields.kind,
      ...(slug === "" || slug === original.slug ? {} : { slug }),
      title: fields.title,
      description: fields.summary,
      tags: KnowledgeFields.tagList(fields),
      ...(sendsBody ? { body: fields.body } : {}),
    };
  },
};

/** What the browser shows beside the list (the Mac's `KnowledgeSelection`). */
export type KnowledgeSelection =
  | { readonly kind: "pinned" }
  | { readonly kind: "entry"; readonly id: string }
  /** The entry being created (its draft has no id yet). */
  | { readonly kind: "new" };

export const KnowledgeSelection = {
  PINNED: { kind: "pinned" } as KnowledgeSelection,
  NEW: { kind: "new" } as KnowledgeSelection,
  entry: (id: string): KnowledgeSelection => ({ kind: "entry", id }),
  same(a: KnowledgeSelection | null, b: KnowledgeSelection | null): boolean {
    if (a === null || b === null) return a === b;
    return a.kind === b.kind && (a.kind !== "entry" || a.id === (b as { id: string }).id);
  },
};

/** The browser of one scope (the Mac's `KnowledgeBrowserState`). */
export interface KnowledgeBrowserState {
  readonly selection: KnowledgeSelection | null;
  /** The entry being edited or created; null while only reading. */
  readonly draft: KnowledgeEntryDraft | null;
  /** In a narrow panel the list and the detail take turns: true shows the detail. */
  readonly showsDetail: boolean;
}

export const KnowledgeBrowserState = {
  EMPTY: { selection: null, draft: null, showsDetail: false } as KnowledgeBrowserState,

  /** The selection shown: the stored one while it exists, else the pinned item, else the first entry. */
  selection(state: KnowledgeBrowserState, entryIds: readonly string[], hasPinned: boolean): KnowledgeSelection | null {
    const stored = state.selection;
    if (stored?.kind === "entry" && entryIds.includes(stored.id)) return stored;
    if (stored?.kind === "new" && state.draft !== null && state.draft.entryId === null) return stored;
    if (hasPinned) return KnowledgeSelection.PINNED;
    const first = entryIds[0];
    return first === undefined ? null : KnowledgeSelection.entry(first);
  },

  /** Whether `selection` is what `draft` edits. */
  isDraftTarget(selection: KnowledgeSelection, draft: KnowledgeEntryDraft): boolean {
    if (selection.kind === "entry") return draft.entryId === selection.id;
    return selection.kind === "new" && draft.entryId === null;
  },
};

/** A move of the browser: to a selection, or to a new entry of a kind. */
export type KnowledgeNavigation = { readonly kind: "select"; readonly selection: KnowledgeSelection } | { readonly kind: "new"; readonly entryKind: KnowledgeKind };

export const KnowledgeNavigation = {
  /**
   * Where `navigation` leads from `state` (the Mac's `navigate`): the new state, or `confirm` when it would
   * drop an editor with changes and the user must say so first.
   */
  apply(state: KnowledgeBrowserState, shown: KnowledgeSelection | null, navigation: KnowledgeNavigation): KnowledgeBrowserState | "confirm" {
    // Coming back to what is shown, or to the entry being edited, keeps its editor.
    if (navigation.kind === "select" && KnowledgeSelection.same(navigation.selection, shown)) return { ...state, showsDetail: true };
    const draft = state.draft;
    if (draft !== null && KnowledgeEntryDraft.hasChanges(draft)) {
      if (navigation.kind === "select" && KnowledgeBrowserState.isDraftTarget(navigation.selection, draft)) {
        return { ...state, selection: navigation.selection, showsDetail: true };
      }
      return "confirm";
    }
    return KnowledgeNavigation.perform(state, navigation);
  },

  /** `navigation` done, dropping any editor that is not of its target. */
  perform(state: KnowledgeBrowserState, navigation: KnowledgeNavigation): KnowledgeBrowserState {
    if (navigation.kind === "new") return { selection: KnowledgeSelection.NEW, draft: KnowledgeEntryDraft.newOf(navigation.entryKind), showsDetail: true };
    const keeps = state.draft !== null && KnowledgeBrowserState.isDraftTarget(navigation.selection, state.draft);
    return { selection: navigation.selection, draft: keeps ? state.draft : null, showsDetail: true };
  },
};

const browsers = new WeakMap<object, Map<string, StateValue<KnowledgeBrowserState>>>();

/** The browser of a scope on an engine, for as long as the app runs; `owner` is the app's client. */
export function knowledgeBrowser(owner: object, engineId: string, scope: KnowledgeScopeRef): StateValue<KnowledgeBrowserState> {
  let byScope = browsers.get(owner);
  if (byScope === undefined) {
    byScope = new Map();
    browsers.set(owner, byScope);
  }
  const key = `${engineId}/${scope.scope}/${scope.projectId ?? ""}`;
  let browser = byScope.get(key);
  if (browser === undefined) {
    browser = new StateValue(KnowledgeBrowserState.EMPTY);
    byScope.set(key, browser);
  }
  return browser;
}
