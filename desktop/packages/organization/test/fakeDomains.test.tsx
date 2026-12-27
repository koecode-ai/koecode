/*
 * The knowledge and project domains this package adds to the fake engine, called through the app's
 * dispatcher as the screens call them: what they answer, and the events another client sees.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { FakeEngine, KoeWireFixtures } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { KnowledgeScopeRef, knowledgeLists } from "../src/index";
import { cleanContext, fakeKnowledge, fakeProject, isPicture, slugOf } from "../src/testing";
import { type Mounted, mountApp } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(): Promise<Mounted> {
  const engine = new FakeEngine({
    projects: [KoeWireFixtures.project(P1, { name: "koecode app" })],
    domains: [fakeKnowledge(), fakeProject()],
    clock: () => 1_000,
  });
  mounted = await mountApp(engine);
  return mounted;
}

const call = <P, R>(m: Mounted, method: Parameters<Mounted["app"]["dispatcher"]["request"]>[1] & { name: string }, params: P) =>
  m.app.dispatcher.request(OWN_ENGINE_ID, method as never, params as never) as Promise<{ kind: string; value?: R; error?: { code?: string } }>;

describe("the fake engine's knowledge and project", () => {
  it("cleans a context as the engine does, and knows a picture by its first bytes", () => {
    expect(cleanContext("  uno\u0000\tdos\n​ ")).toBe("uno\tdos");
    expect(cleanContext(" \n ")).toBeUndefined();
    expect(cleanContext("x".repeat(9000))?.length).toBe(8000);
    expect(isPicture(PNG)).toBe(true);
    expect(isPicture(new Uint8Array([0xff, 0xd8, 0xff, 0xe0]))).toBe(true);
    expect(isPicture(new TextEncoder().encode("GIF89a"))).toBe(true);
    expect(isPicture(new TextEncoder().encode("hola"))).toBe(false);
    expect(slugOf("  Publicar una versión ")).toBe("publicar-una-version");
  });

  it("saves the context, the name, the colour, the icon and the picture, each with project.upsert", async () => {
    const m = await mount();
    const project = () => m.app.client.state.value.engine(OWN_ENGINE_ID)?.state.projects.get(P1);

    expect((await call(m, RpcMethods.ProjectSetContext, { projectId: P1, context: "  # Qué es\n" })).kind).toBe("done");
    await m.settle();
    expect(project()?.context).toBe("# Qué es");
    expect(project()?.contextUpdatedBy).toBe("user");
    expect(project()?.contextUpdatedAt).toBe(1_000);

    await call(m, RpcMethods.ProjectUpdate, { projectId: P1, name: " Otro ", color: "purple" });
    await m.settle();
    expect([project()?.name, project()?.color]).toEqual(["Otro", "purple"]);
    expect((await call(m, RpcMethods.ProjectUpdate, { projectId: P1, name: " " })).error?.code).toBe("invalid_params");

    expect((await call(m, RpcMethods.ProjectSetImage, { projectId: P1, data: new TextEncoder().encode("hola") })).error?.code).toBe("invalid_params");
    await call(m, RpcMethods.ProjectSetImage, { projectId: P1, data: PNG });
    await m.settle();
    expect(project()?.image?.hash).toMatch(/^[0-9a-f]{64}$/);
    expect(project()?.image?.bytes).toBe(PNG.length);
    // A new icon drops the picture.
    await call(m, RpcMethods.ProjectUpdate, { projectId: P1, icon: "star.fill" });
    await m.settle();
    expect(project()?.image).toBeUndefined();
    expect(project()?.icon).toBe("star.fill");

    await call(m, RpcMethods.ProjectSetImage, { projectId: P1, data: PNG });
    await call(m, RpcMethods.ProjectSetImage, { projectId: P1 });
    await m.settle();
    expect(project()?.image).toBeUndefined();
  });

  it("saves, reads, converts, reviews and deletes entries with their events", async () => {
    const m = await mount();
    const scope = KnowledgeScopeRef.project(P1);
    await m.app.dispatcher.loadList(OWN_ENGINE_ID, knowledgeLists, scope);
    const held = () => m.app.client.state.value.held(OWN_ENGINE_ID, knowledgeLists, scope)?.entries ?? [];

    const missing = await call(m, RpcMethods.KnowledgeSave, { scope: "project", projectId: P1, kind: "note", title: "Nota", description: "" });
    expect(missing.error?.code).toBe("invalid_params");
    const saved = await call<unknown, { entry: { id: string; slug: string; author: string; reviewed: boolean } }>(m, RpcMethods.KnowledgeSave, {
      scope: "project",
      projectId: P1,
      kind: "procedure",
      title: "Publicar una versión",
      description: "Cuándo publicar",
      tags: ["Web", "web", " app "],
      body: "# Pasos",
    });
    const entry = saved.value!.entry;
    expect([entry.slug, entry.author, entry.reviewed]).toEqual(["publicar-una-version", "user", true]);
    await m.settle();
    expect(held().map((item) => [item.title, item.tags])).toEqual([["Publicar una versión", ["web", "app"]]]);

    const taken = await call(m, RpcMethods.KnowledgeSave, { scope: "project", projectId: P1, kind: "note", title: "Otra", description: "d", body: "b", slug: "publicar-una-version" });
    expect(taken.error?.code).toBe("conflict");

    const read = await call<unknown, { body: string }>(m, RpcMethods.KnowledgeGet, { scope: "project", projectId: P1, entryId: entry.id });
    expect(read.value?.body).toBe("# Pasos");
    await call(m, RpcMethods.KnowledgeSetKind, { scope: "project", projectId: P1, entryId: entry.id, kind: "note" });
    await m.settle();
    expect(held()[0]?.kind).toBe("note");

    const search = await call<unknown, { hits: { entry: { id: string } }[] }>(m, RpcMethods.KnowledgeSearch, { query: "publicar", projectId: P1 });
    expect(search.value?.hits.map((hit) => hit.entry.id)).toEqual([entry.id]);

    await call(m, RpcMethods.KnowledgeDelete, { scope: "project", projectId: P1, entryId: entry.id });
    await m.settle();
    expect(held()).toEqual([]);
  });
});
