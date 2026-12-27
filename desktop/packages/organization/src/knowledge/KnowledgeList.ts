import type { HeldListKind } from "@koe/state";
import {
  type KnowledgeEntry,
  type KnowledgeListParams,
  type KnowledgeListResult,
  type KnowledgeScope,
  RpcMethods,
} from "@koecode/koewire";

/** Whose entries: the global ones (no project) or a project's. Android's `KnowledgeScopeRef`. */
export interface KnowledgeScopeRef {
  readonly scope: KnowledgeScope;
  readonly projectId: string | undefined;
}

export const KnowledgeScopeRef = {
  GLOBAL: { scope: "global", projectId: undefined } as KnowledgeScopeRef,

  project: (projectId: string): KnowledgeScopeRef => ({ scope: "project", projectId }),

  /** The scope an event or a hit names (a global one with no project, whatever it says). */
  of(scope: KnowledgeScope, projectId: string | undefined): KnowledgeScopeRef {
    return scope === "project" && projectId !== undefined ? KnowledgeScopeRef.project(projectId) : { scope, projectId: undefined };
  },

  /** `knowledge.list`'s params for `ref`. */
  params(ref: KnowledgeScopeRef): KnowledgeListParams {
    return ref.projectId === undefined ? { scope: ref.scope } : { scope: ref.scope, projectId: ref.projectId };
  },
};

/** Titles compared as the iPhone does (`localizedCaseInsensitiveCompare`): case ignored, accents not. */
const titleOrder = new Intl.Collator(undefined, { sensitivity: "accent" });

function sorted(entries: readonly KnowledgeEntry[]): KnowledgeEntry[] {
  return [...entries].sort((a, b) => titleOrder.compare(a.title, b.title));
}

/**
 * A scope's knowledge entries as this app holds them: sorted by title, case
 * ignored. Immutable; events change it through {@link knowledgeLists}.
 * Android's `KnowledgeList`.
 */
export class KnowledgeList {
  /** Sorted by title, case ignored. */
  readonly entries: readonly KnowledgeEntry[];

  constructor(entries: readonly KnowledgeEntry[]) {
    this.entries = entries;
  }

  static of(result: KnowledgeListResult): KnowledgeList {
    return new KnowledgeList(sorted(result.entries));
  }

  /** `knowledge.upsert`: the whole entry, replaced or added, in its place by title. */
  upsert(entry: KnowledgeEntry): KnowledgeList {
    return new KnowledgeList(sorted([...this.entries.filter((item) => item.id !== entry.id), entry]));
  }

  /** `knowledge.removed`. */
  remove(entryId: string): KnowledgeList {
    return new KnowledgeList(this.entries.filter((item) => item.id !== entryId));
  }
}

const keyOf = (ref: KnowledgeScopeRef): string => (ref.scope === "project" && ref.projectId !== undefined ? `project/${ref.projectId}` : ref.scope);

/** A scope's knowledge as a held list of the engine's state: `knowledge.list`, `knowledge.upsert` and `.removed`. */
export const knowledgeLists: HeldListKind<KnowledgeScopeRef, KnowledgeListParams, KnowledgeListResult, KnowledgeList> = {
  id: "organization.knowledge",
  method: RpcMethods.KnowledgeList,
  keyOf,
  params: (ref) => KnowledgeScopeRef.params(ref),
  fromResult: (result) => KnowledgeList.of(result),
  reduce(list, frame, ref) {
    const message = frame.message;
    if (message.type !== "knowledge.upsert" && message.type !== "knowledge.removed") return null;
    if (keyOf(KnowledgeScopeRef.of(message.scope, message.projectId)) !== keyOf(ref)) return null;
    return message.type === "knowledge.upsert" ? list.upsert(message.entry) : list.remove(message.entryId);
  },
};
