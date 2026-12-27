import type { KnowledgeEntry, KnowledgeHit } from "@koecode/koewire";
import { KnowledgeScopeRef } from "./KnowledgeList";

/** What a screen shows of a held list (Android's `Loadable`). */
export type ListContent<T> =
  /** Waiting for its list call, or for the engine to connect. */
  | { readonly kind: "loading" }
  /** It did not load: an error with «Reintentar». */
  | { readonly kind: "failed" }
  /** What the screen shows of the list held. */
  | { readonly kind: "loaded"; readonly items: T };

export const ListContent = {
  loading: { kind: "loading" } as ListContent<never>,
  failed: { kind: "failed" } as ListContent<never>,
  loaded: <T>(items: T): ListContent<T> => ({ kind: "loaded", items }),
  /** `items` of the list held; without it, `failed` or still loading. */
  of<T>(items: T | undefined, failed: boolean): ListContent<T> {
    if (items !== undefined) return ListContent.loaded(items);
    return failed ? ListContent.failed : ListContent.loading;
  },
};

/** The list's selector: the session's project, or the global entries. */
export type KnowledgeTab = "project" | "global";

export const KnowledgeTab = {
  /** «Proyecto» only when the session has a project, first; «Global» always. */
  available(projectId: string | undefined): readonly KnowledgeTab[] {
    return projectId !== undefined ? ["project", "global"] : ["global"];
  },
};

/** An entry with the scope it lives in (what opening it names). */
export interface KnowledgeItem {
  readonly scope: KnowledgeScopeRef;
  readonly entry: KnowledgeEntry;
}

export const KnowledgeItem = {
  of(hit: KnowledgeHit): KnowledgeItem {
    return { scope: KnowledgeScopeRef.of(hit.scope, hit.projectId), entry: hit.entry };
  },
};

/** What a search shows in place of the list. */
export type KnowledgeSearchContent =
  | { readonly kind: "searching" }
  /** The engine did not answer: an error with «Reintentar». */
  | { readonly kind: "failed" }
  /** The hits, best first. */
  | { readonly kind: "hits"; readonly items: readonly KnowledgeItem[] };

/** The knowledge screen: the selector, the selected scope's list, and the search when there is a query. */
export interface KnowledgePage {
  readonly tabs: readonly KnowledgeTab[];
  readonly tab: KnowledgeTab;
  /** The selected scope's entries, sorted by title; empty: `knowledge_list_none`. */
  readonly list: ListContent<readonly KnowledgeItem[]>;
  readonly query: string;
  /** Null without a query: the list shows. */
  readonly search: KnowledgeSearchContent | null;
}

/** Who changed an entry last, as the iPhone names them (`KnowledgeAuthor.shortName`). */
export type KnowledgeWriter =
  | { readonly kind: "user" }
  /** Koe. */
  | { readonly kind: "orchestrator" }
  | { readonly kind: "session"; readonly name: string }
  /** An author this version does not know, or a session without its name. */
  | { readonly kind: "unknown" };

export const KnowledgeWriter = {
  of(entry: Pick<KnowledgeEntry, "author" | "authorSession">): KnowledgeWriter {
    switch (entry.author) {
      case "user":
        return { kind: "user" };
      case "orchestrator":
        return { kind: "orchestrator" };
      case "session": {
        const name = entry.authorSession;
        return name !== undefined && name.trim() !== "" ? { kind: "session", name } : { kind: "unknown" };
      }
      default:
        return { kind: "unknown" };
    }
  },
};

/** The skill a procedure is served as (`/global:<slug>`, `/project:<slug>`): the iPhone's `skillName`. */
export function skillName(scope: KnowledgeScopeRef, slug: string): string {
  return `/${scope.scope}:${slug}`;
}

/** When an entry changed, never after `now`: the engine's clock may be ahead of this computer's. */
export function changedAt(entry: Pick<KnowledgeEntry, "updatedAt">, now: number): number {
  return Math.min(entry.updatedAt, now);
}

/** An entry being read: its body and attached files (`knowledge.get`). */
export type KnowledgeEntryContent =
  | { readonly kind: "loading" }
  /** The engine did not answer: an error with «Reintentar». */
  | { readonly kind: "failed" }
  /** It no longer exists (`not_found`, or `knowledge.removed`). */
  | { readonly kind: "gone" }
  | { readonly kind: "loaded"; readonly entry: KnowledgeEntry; readonly body: string; readonly files: readonly string[] };

/** The reader: the entry's scope, what it shows, and whether «Marcar como revisada» is in flight. */
export interface KnowledgeEntryPage {
  readonly scope: KnowledgeScopeRef;
  readonly content: KnowledgeEntryContent;
  readonly marking: boolean;
}
