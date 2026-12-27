import type { Frame, RpcMethod } from "@koecode/koewire";

/**
 * A kind of list that a screen loads into the engine's state and the engine's events keep current
 * (Android's `HeldList`, whose fixed fields `taskLists`, `knowledgeLists`… become this registry):
 * the call that loads it, where its result lands and how its events change it. Each task defines its own
 * in its package (tasks, knowledge, processes, plans) and names them in its `Feature.heldLists`; the
 * common reducer is never edited.
 *
 * The state holds one list per kind and key: `held[kind.id][kind.keyOf(key)]`. The store loads it between
 * two events ({@link EngineStore.load}), and loads every held list again with the sessions and after a gap.
 */
// `any` by default: the state and the registry hold kinds of any key, params, result and list.
export interface HeldListKind<Key = any, Params = any, Result = any, List = any> {
  /** Unique among every feature's kinds (`tasks`, `knowledge`…); a repeated id fails when the app starts. */
  readonly id: string;

  /** The loading call (`task.list`, `knowledge.list`…). What the engine must offer to load it. */
  readonly method: RpcMethod<Params, Result>;

  /** The key as a string: the list's place in the state. */
  keyOf(key: Key): string;

  /** The call's params for `key`: the whole list, or its first page ({@link pages}). */
  params(key: Key): Params;

  /** The list a result of the call is. */
  fromResult(result: Result, key: Key): List;

  /** How the rest of a list that comes in pages is asked for and joined; none: one answer is all of it. */
  readonly pages?: HeldListPages<Key, Params, Result, List>;

  /**
   * `list` (of `key`) after an event, or null when the event is not for it. Not called for an event the
   * loaded result already had ({@link HeldEntry.asOfSeq}). A kind without it only changes by loading.
   */
  reduce?(list: List, frame: Frame, key: Key): List | null;

  /** An event left `list` to be loaded again (a count only the engine knows): the store reloads it at once. */
  stale?(list: List): boolean;

  /** `list` as it is while that reload runs: no longer {@link stale}, whatever the load's outcome. */
  reloading?(list: List): List;
}

/**
 * A list that comes in pages ({@link HeldListKind.pages}). The store asks for them one after another, with the
 * events waiting, and the state gets the list once it has them.
 */
export interface HeldListPages<Key = any, Params = any, Result = any, List = any> {
  /** The params of the page that follows what `list` has; null when it has them all. */
  next(list: List, key: Key): Params | null;

  /** `list` with what `page` brings. It stays at the `seq` of its first page: the events after it say the rest. */
  add(list: List, page: Result): List;
}

/** One held list: its kind, its key and what it holds now. */
export interface HeldEntry<Key = any, List = any> {
    readonly kind: HeldListKind<Key, any, any, List>;
  readonly key: Key;
  readonly list: List;
  /** The event its result was current at: the ones up to it are already in it. */
  readonly asOfSeq: number;
}

/** The held lists of a state, by kind id and key. */
export type HeldLists = ReadonlyMap<string, ReadonlyMap<string, HeldEntry>>;

/**
 * The kinds of held list the features registered (`Feature.heldLists`): a repeated id is an error that
 * names it.
 */
export class HeldListRegistry {
  private readonly kinds = new Map<string, HeldListKind>();

  constructor(kinds: Iterable<HeldListKind> = []) {
    for (const kind of kinds) this.register(kind);
  }

  register(kind: HeldListKind): void {
    if (this.kinds.has(kind.id)) throw new Error(`held list kind registered twice: ${kind.id}`);
    this.kinds.set(kind.id, kind);
  }

  get(id: string): HeldListKind | undefined {
    return this.kinds.get(id);
  }

  all(): HeldListKind[] {
    return [...this.kinds.values()];
  }
}
