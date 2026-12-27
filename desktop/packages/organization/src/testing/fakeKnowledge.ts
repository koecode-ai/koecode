/*
 * The knowledge base of the fake engine: `knowledge.list`, `.get`, `.search`, `.save`, `.set_kind`,
 * `.mark_reviewed` and `.delete`, with their events, as the engine does them (engine/internal/domain/knowledge):
 * a save by a client is the user's and reviewed; a new entry needs a title, a description, a kind and a body;
 * the slug comes from the title (made unique) unless one is asked for, and an asked one already taken is a
 * `conflict`. The tests give it to `new FakeEngine({ domains: [fakeKnowledge()] })`; nothing here ships in the app.
 */
import { type FakeDomain, type FakeEngine, type FakeEngineContext, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { type KnowledgeEntry, type KnowledgeHit, type KnowledgeScope, RpcMethods } from "@koecode/koewire";

/** An entry and what `knowledge.get` adds to it. */
export interface FakeKnowledgeDoc {
  readonly entry: KnowledgeEntry;
  readonly body: string;
  readonly files: readonly string[];
}

/** A scope's key: `global`, or the project's id. */
const keyOf = (scope: KnowledgeScope, projectId: string | undefined): string => (scope === "project" && projectId !== undefined ? projectId : "global");

const MAX_SLUG = 64;

/** A slug as the engine normalises it: lower-case letters, digits and hyphens. */
export function slugOf(text: string): string {
  return text
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, MAX_SLUG)
    .replace(/-+$/g, "");
}

/** The fake engine's knowledge; {@link FakeKnowledge.docs} and {@link FakeKnowledge.upsert} for the tests. */
export class FakeKnowledge implements FakeDomain {
  readonly id = "knowledge";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  private readonly scopes = new Map<string, FakeKnowledgeDoc[]>();
  private engine: FakeEngine | null = null;
  private ids = 0;

  /** `seed`: by scope (`global`, or a project's id), the entries with their bodies. */
  constructor(seed: Readonly<Record<string, readonly FakeKnowledgeDoc[]>> = {}) {
    for (const [key, docs] of Object.entries(seed)) this.scopes.set(key, [...docs]);
    const M = RpcMethods;
    this.methods = {
      [M.KnowledgeList.name]: fakeMethod(M.KnowledgeList, ({ scope, projectId }, ctx) => {
        const missing = this.missing(scope, projectId, ctx);
        if (missing !== null) return missing;
        return { entries: this.list(scope, projectId).map((doc) => doc.entry) };
      }),
      [M.KnowledgeGet.name]: fakeMethod(M.KnowledgeGet, ({ scope, projectId, entryId }) => {
        const doc = this.find(scope, projectId, entryId);
        return doc === undefined ? notFound(entryId) : { entry: doc.entry, body: doc.body, files: doc.files };
      }),
      [M.KnowledgeSearch.name]: fakeMethod(M.KnowledgeSearch, ({ query, scope, projectId }) => {
        const words = query.toLowerCase().split(/\s+/).filter((word) => word !== "");
        const scopes: [KnowledgeScope, string | undefined][] =
          scope !== undefined ? [[scope, projectId]] : [["global", undefined], ...(projectId === undefined ? [] : [["project", projectId] as [KnowledgeScope, string]])];
        const hits: KnowledgeHit[] = [];
        for (const [kind, id] of scopes) {
          for (const doc of this.list(kind, id)) {
            const score = scoreOf(doc, words);
            if (score > 0) hits.push({ scope: kind, ...(kind === "project" && id !== undefined ? { projectId: id } : {}), entry: doc.entry, score });
          }
        }
        return { hits: hits.sort((a, b) => b.score - a.score) };
      }),
      [M.KnowledgeSave.name]: fakeMethod(M.KnowledgeSave, (params, ctx) => {
        const missing = this.missing(params.scope, params.projectId, ctx);
        if (missing !== null) return missing;
        const docs = this.list(params.scope, params.projectId);
        const previous = params.entryId === undefined ? undefined : docs.find((doc) => doc.entry.id === params.entryId);
        if (params.entryId !== undefined && previous === undefined) return notFound(params.entryId);
        const title = (params.title ?? previous?.entry.title ?? "").trim();
        const description = (params.description ?? previous?.entry.description ?? "").replaceAll("\n", " ").trim();
        const kind = params.kind ?? previous?.entry.kind;
        if (title === "") return new FakeRpcError("invalid_params", "title is required");
        if (description === "") return new FakeRpcError("invalid_params", "description is required");
        if (kind === undefined) return new FakeRpcError("invalid_params", "kind is required");
        if (previous === undefined && (params.body ?? "").trim() === "") return new FakeRpcError("invalid_params", "body is required");
        const taken = (slug: string) => docs.some((doc) => doc.entry.slug === slug && doc.entry.id !== previous?.entry.id);
        let slug: string;
        const asked = params.slug?.trim() ?? "";
        if (asked !== "") {
          slug = slugOf(asked);
          if (slug === "") return new FakeRpcError("invalid_params", `invalid slug '${asked}'`);
          if (taken(slug)) return new FakeRpcError("conflict", `another entry of this scope is already called '${slug}'`);
        } else if (previous !== undefined) {
          slug = previous.entry.slug;
        } else {
          const base = slugOf(title) || "entry";
          slug = base;
          for (let n = 2; taken(slug); n++) slug = `${base.slice(0, MAX_SLUG - `-${n}`.length)}-${n}`;
        }
        const now = ctx.engine.clock();
        const entry: KnowledgeEntry = {
          id: previous?.entry.id ?? this.nextId(),
          kind,
          slug,
          title,
          description,
          tags: tagsOf(params.tags ?? previous?.entry.tags ?? []),
          createdAt: previous?.entry.createdAt ?? now,
          updatedAt: now,
          author: "user",
          reviewed: true,
        };
        this.put(params.scope, params.projectId, { entry, body: params.body ?? previous?.body ?? "", files: previous?.files ?? [] }, ctx.engine);
        return { entry };
      }),
      [M.KnowledgeSetKind.name]: fakeMethod(M.KnowledgeSetKind, ({ scope, projectId, entryId, kind }, ctx) => {
        const doc = this.find(scope, projectId, entryId);
        if (doc === undefined) return notFound(entryId);
        // The author and the review mark stay: moving the folder is not a review.
        const entry: KnowledgeEntry = { ...doc.entry, kind, updatedAt: ctx.engine.clock() };
        this.put(scope, projectId, { ...doc, entry }, ctx.engine);
        return { entry };
      }),
      [M.KnowledgeMarkReviewed.name]: fakeMethod(M.KnowledgeMarkReviewed, ({ scope, projectId, entryId }, ctx) => {
        const doc = this.find(scope, projectId, entryId);
        if (doc === undefined) return notFound(entryId);
        if (doc.entry.reviewed) return { entry: doc.entry };
        const entry: KnowledgeEntry = { ...doc.entry, reviewed: true, updatedAt: ctx.engine.clock() };
        this.put(scope, projectId, { ...doc, entry }, ctx.engine);
        return { entry };
      }),
      [M.KnowledgeDelete.name]: fakeMethod(M.KnowledgeDelete, ({ scope, projectId, entryId }, ctx) => {
        if (this.find(scope, projectId, entryId) === undefined) return notFound(entryId);
        this.scopes.set(
          keyOf(scope, projectId),
          this.list(scope, projectId).filter((doc) => doc.entry.id !== entryId),
        );
        ctx.emit({ type: "knowledge.removed", scope, ...(scope === "project" && projectId !== undefined ? { projectId } : {}), entryId });
        return {};
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** The entries of a scope (`global`, or a project's id) as the engine holds them. */
  docs(key: string): readonly FakeKnowledgeDoc[] {
    return this.scopes.get(key) ?? [];
  }

  /** A change by another client or an agent: `doc` replaced or added, with its event. */
  upsert(key: string, doc: FakeKnowledgeDoc): void {
    const scope: KnowledgeScope = key === "global" ? "global" : "project";
    this.put(scope, key === "global" ? undefined : key, doc, this.engine);
  }

  private list(scope: KnowledgeScope, projectId: string | undefined): FakeKnowledgeDoc[] {
    return this.scopes.get(keyOf(scope, projectId)) ?? [];
  }

  private find(scope: KnowledgeScope, projectId: string | undefined, entryId: string): FakeKnowledgeDoc | undefined {
    return this.list(scope, projectId).find((doc) => doc.entry.id === entryId.toLowerCase());
  }

  private put(scope: KnowledgeScope, projectId: string | undefined, doc: FakeKnowledgeDoc, engine: FakeEngine | null): void {
    const list = this.list(scope, projectId);
    const at = list.findIndex((item) => item.entry.id === doc.entry.id);
    this.scopes.set(keyOf(scope, projectId), at >= 0 ? list.map((item, index) => (index === at ? doc : item)) : [...list, doc]);
    engine?.emit({ type: "knowledge.upsert", scope, ...(scope === "project" && projectId !== undefined ? { projectId } : {}), entry: doc.entry });
  }

  private missing(scope: KnowledgeScope, projectId: string | undefined, ctx: FakeEngineContext): FakeRpcError | null {
    if (scope !== "project") return null;
    if (projectId === undefined) return new FakeRpcError("invalid_params", "a project scope needs its project");
    return ctx.state.project(projectId) === undefined ? new FakeRpcError("not_found", `no project ${projectId}`) : null;
  }

  private nextId(): string {
    this.ids++;
    return `6b0e0000-0000-4000-8000-${this.ids.toString(16).padStart(12, "0")}`;
  }
}

/** The knowledge domain of the fake engine, seeded by scope (`global`, or a project's id). */
export function fakeKnowledge(seed: Readonly<Record<string, readonly FakeKnowledgeDoc[]>> = {}): FakeKnowledge {
  return new FakeKnowledge(seed);
}

function notFound(entryId: string): FakeRpcError {
  return new FakeRpcError("not_found", `no entry ${entryId}`);
}

function tagsOf(tags: readonly string[]): string[] {
  const kept: string[] = [];
  for (const tag of tags) {
    const clean = tag.trim().toLowerCase();
    if (clean !== "" && !kept.includes(clean)) kept.push(clean);
  }
  return kept;
}

/** The engine's score: per word, title 6, slug 5, tags 4, description 3, body 1. */
function scoreOf(doc: FakeKnowledgeDoc, words: readonly string[]): number {
  let score = 0;
  for (const word of words) {
    if (doc.entry.title.toLowerCase().includes(word)) score += 6;
    if (doc.entry.slug.includes(word)) score += 5;
    if (doc.entry.tags.some((tag) => tag.includes(word))) score += 4;
    if (doc.entry.description.toLowerCase().includes(word)) score += 3;
    if (doc.body.toLowerCase().includes(word)) score += 1;
  }
  return score;
}
