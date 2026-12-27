import { type EngineId, type ReadonlyState, type SessionEvent, StateValue } from "@koe/koewire-client";
import { type ActionProblem, actionProblem, type ActionResult, type ClientState, type EngineEventHandler } from "@koe/state";
import { type KnowledgeEntry, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { HeldListLoader, type ListCalls, type ListClient, alsoOn } from "../common/HeldListLoader";
import {
  type KnowledgeEntryContent,
  type KnowledgeEntryPage,
  KnowledgeItem,
  type KnowledgePage,
  type KnowledgeSearchContent,
  KnowledgeTab,
  ListContent,
} from "./KnowledgeFacts";
import { KnowledgeScopeRef, knowledgeLists } from "./KnowledgeList";

/** The calls the knowledge screens make: the app's {@link ClientDispatcher}. */
export interface KnowledgeCalls extends ListCalls {
  request<P, R>(engineId: EngineId, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/** What the reader needs of the app besides a {@link ListClient}: the engine's events (`ClientStore.onEvent`). */
export interface EventClient extends ListClient {
  onEvent(engineId: EngineId, handler: EngineEventHandler): () => void;
}

/** How long after the last change of the search field the search is sent. */
export const SEARCH_DELAY_MS = 250;

/**
 * The knowledge base as one session sees it: the
 * {@link page} with the selector «Proyecto» / «Global» (`projectId`'s entries, or the global ones), the
 * selected scope's list, held in the engine's state and kept by its events, and the search.
 *
 * The selected scope's list is loaded by a {@link HeldListLoader} (when the engine can answer and the state
 * does not hold it, again when the engine comes back, or on {@link retry}). A search ({@link search}) asks
 * `knowledge.search` for the global entries and the project's, `searchDelayMs` after the last change; a
 * newer one replaces it, so an old answer never replaces a newer one.
 */
export class KnowledgeModel {
  readonly page: ReadonlyState<KnowledgePage>;

  private readonly tabs: readonly KnowledgeTab[];
  private readonly tab: StateValue<KnowledgeTab>;
  private readonly query = new StateValue("");
  private readonly found = new StateValue<KnowledgeSearchContent | null>(null);
  private readonly pageValue: StateValue<KnowledgePage>;
  private readonly lists: HeldListLoader<KnowledgeScopeRef>;
  private readonly stops: (() => void)[] = [];
  private searching = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private readonly client: ListClient;
  private readonly calls: KnowledgeCalls;
  private readonly engineId: EngineId;
  private readonly projectId: string | undefined;
  private readonly searchDelayMs: number;

  constructor(client: ListClient, calls: KnowledgeCalls, engineId: EngineId, projectId: string | undefined, searchDelayMs: number = SEARCH_DELAY_MS) {
    this.client = client;
    this.calls = calls;
    this.engineId = engineId;
    this.projectId = projectId;
    this.searchDelayMs = searchDelayMs;
    this.tabs = KnowledgeTab.available(projectId);
    this.tab = new StateValue(this.tabs[0]!);
    this.lists = new HeldListLoader(alsoOn(client, this.tab), calls, engineId, knowledgeLists);
    this.pageValue = new StateValue(this.compute(client.state.value));
    this.page = this.pageValue;
    const update = () => this.pageValue.set(this.compute(this.client.state.value));
    this.stops.push(client.state.subscribe(update), this.tab.subscribe(update), this.lists.failed.subscribe(update), this.query.subscribe(update), this.found.subscribe(update));
    this.lists.follow(() => this.scopeOf(this.tab.value));
  }

  /** Stops following the state and lets the lists go. */
  dispose(): void {
    for (const stop of this.stops) stop();
    this.cancelSearch();
    this.lists.dispose();
  }

  select(tab: KnowledgeTab): void {
    if (this.tabs.includes(tab)) this.tab.set(tab);
  }

  /** «Reintentar» on the list. */
  retry(): Promise<void> {
    return this.lists.retry(this.scopeOf(this.tab.value));
  }

  /** The search field changed: `text` searched (trimmed); blank shows the list again. */
  search(text: string): void {
    this.query.set(text);
    this.cancelSearch();
    const words = text.trim();
    if (words === "") {
      this.found.set(null);
      return;
    }
    // The hits of the previous words stay while the new ones come.
    const shown = this.found.value;
    this.found.set(shown?.kind === "hits" ? shown : { kind: "searching" });
    const generation = this.searching;
    const run = async () => {
      this.timer = null;
      const result = await this.calls.request(this.engineId, RpcMethods.KnowledgeSearch, {
        query: words,
        ...(this.projectId === undefined ? {} : { projectId: this.projectId }),
      });
      if (generation !== this.searching) return;
      this.found.set(result.kind === "done" ? { kind: "hits", items: result.value.hits.map(KnowledgeItem.of) } : { kind: "failed" });
    };
    if (this.searchDelayMs <= 0) void run();
    else this.timer = setTimeout(() => void run(), this.searchDelayMs);
  }

  /** «Reintentar» on a search. */
  retrySearch(): void {
    this.search(this.query.value);
  }

  private cancelSearch(): void {
    this.searching++;
    if (this.timer !== null) clearTimeout(this.timer);
    this.timer = null;
  }

  private scopeOf(tab: KnowledgeTab): KnowledgeScopeRef {
    return tab === "project" && this.projectId !== undefined ? KnowledgeScopeRef.project(this.projectId) : KnowledgeScopeRef.GLOBAL;
  }

  private compute(state: ClientState): KnowledgePage {
    const tab = this.tab.value;
    const scope = this.scopeOf(tab);
    const held = state.held(this.engineId, knowledgeLists, scope);
    const items = held?.entries.map((entry): KnowledgeItem => ({ scope, entry }));
    return { tabs: this.tabs, tab, list: ListContent.of(items, this.lists.failed.value), query: this.query.value, search: this.found.value };
  }
}

/**
 * One knowledge entry, read: `knowledge.get` when the engine can answer (and on
 * {@link retry}), kept current by the engine's events: a `knowledge.upsert` of the entry shows at once and
 * its body is read again when it changed; `knowledge.removed` leaves it gone. After a reconnection or a gap,
 * when events may have been missed, it is read again quietly. «Marcar como revisada» ({@link markReviewed})
 * sends `knowledge.mark_reviewed`; the change arrives with the event.
 */
export class KnowledgeEntryModel {
  readonly page: ReadonlyState<KnowledgeEntryPage>;
  /** The last action that was not done, until it is dismissed or another one is done. */
  readonly problem = new StateValue<ActionProblem | null>(null);

  private readonly pageValue: StateValue<KnowledgeEntryPage>;
  private readonly stops: (() => void)[] = [];
  private reading = 0;
  private disposed = false;
  private readonly calls: KnowledgeCalls;
  private readonly engineId: EngineId;
  private readonly scope: KnowledgeScopeRef;
  private readonly entryId: string;

  constructor(client: EventClient, calls: KnowledgeCalls, engineId: EngineId, scope: KnowledgeScopeRef, entryId: string) {
    this.calls = calls;
    this.engineId = engineId;
    this.scope = scope;
    this.entryId = entryId;
    this.pageValue = new StateValue<KnowledgeEntryPage>({ scope, content: { kind: "loading" }, marking: false });
    this.page = this.pageValue;
    let usable = false;
    const follow = (state: ClientState) => {
      const engine = state.engine(engineId);
      const now = engine !== undefined && engine.canDo(RpcMethods.KnowledgeGet);
      if (now && !usable) this.readAgain();
      usable = now;
    };
    this.stops.push(
      client.state.subscribe(follow),
      client.onEvent(engineId, (_, event) => this.hear(event)),
    );
    follow(client.state.value);
  }

  dispose(): void {
    this.disposed = true;
    this.reading++;
    for (const stop of this.stops) stop();
  }

  /** «Reintentar». */
  retry(): void {
    this.read(false);
  }

  /** «Marcar como revisada»: one at a time; what went wrong is in {@link problem}. */
  async markReviewed(): Promise<void> {
    if (this.pageValue.value.marking) return;
    this.set({ marking: true });
    const result = await this.calls.request(this.engineId, RpcMethods.KnowledgeMarkReviewed, { ...this.where(), entryId: this.entryId });
    this.set({ marking: false });
    this.problem.set(actionProblem(result));
  }

  private hear(event: SessionEvent): void {
    if (event.kind === "resynced") {
      if (event.gap) this.readAgain();
      return;
    }
    if (event.kind !== "event") return;
    const message = event.frame.message;
    if (message.type === "knowledge.upsert") {
      if (this.isThis(KnowledgeScopeRef.of(message.scope, message.projectId), message.entry.id)) this.changed(message.entry);
    } else if (message.type === "knowledge.removed") {
      if (this.isThis(KnowledgeScopeRef.of(message.scope, message.projectId), message.entryId)) this.gone();
    }
  }

  /** The engine can answer (again), or events were missed: read what is not shown, quietly what is. */
  private readAgain(): void {
    switch (this.pageValue.value.content.kind) {
      case "loading":
      case "failed":
        this.read(false);
        break;
      case "loaded":
        this.read(true);
        break;
      case "gone":
        break;
    }
  }

  private isThis(scope: KnowledgeScopeRef, id: string): boolean {
    return scope.scope === this.scope.scope && scope.projectId === this.scope.projectId && id === this.entryId;
  }

  /** The entry as the engine tells it now: shown at once; its body read again when it changed. */
  private changed(entry: KnowledgeEntry): void {
    const loaded = this.pageValue.value.content;
    if (loaded.kind !== "loaded") return;
    this.set({ content: { ...loaded, entry } });
    if (entry.updatedAt !== loaded.entry.updatedAt) this.read(true);
  }

  private gone(): void {
    this.reading++;
    this.set({ content: { kind: "gone" } });
  }

  /** `knowledge.get`; `quietly` keeps what is shown while it comes, and when it fails. */
  private read(quietly: boolean): void {
    const generation = ++this.reading;
    if (!quietly) this.set({ content: { kind: "loading" } });
    void this.calls.request(this.engineId, RpcMethods.KnowledgeGet, { ...this.where(), entryId: this.entryId }).then((result) => {
      if (generation !== this.reading || this.disposed) return;
      let content: KnowledgeEntryContent;
      if (result.kind === "done") content = { kind: "loaded", entry: result.value.entry, body: result.value.body, files: result.value.files };
      else if (result.kind === "failed" && result.error.code === "not_found") content = { kind: "gone" };
      else if (quietly) return;
      else content = { kind: "failed" };
      this.set({ content });
    });
  }

  private where(): { scope: KnowledgeScopeRef["scope"]; projectId?: string } {
    return KnowledgeScopeRef.params(this.scope);
  }

  private set(change: Partial<KnowledgeEntryPage>): void {
    this.pageValue.set({ ...this.pageValue.value, ...change });
  }
}
