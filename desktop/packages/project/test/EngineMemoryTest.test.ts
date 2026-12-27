/*
 * What the user left half done on an engine (a file's unsaved text in Files and in Git) while the engine loses its
 * connection, is hidden and shown again, is removed, or is replaced by another pairing under the same id.
 */
import { StateValue } from "@koe/koewire-client";
import { ClientStore, type EngineLinkEntry, type EnginePairings, sessionRef } from "@koe/state";
import { type AppContext, UnsavedFiles } from "@koe/shell";
import { FakeHost, FakeLink, KoeWireFixtures, settle } from "@koe/testing";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { followUnsaved } from "../src/common/unsaved";
import { GitChangeKind } from "../src/git/GitDiffParser";
import { type FilesCalls, FilesModel, filesMemoryOf, gitTabMemoryOf } from "../src/index";

const ENGINE = "engine-b";
const S = "6f9619ff-8b86-d011-b42d-00c04fc964ff";
const REF = sessionRef(ENGINE, S);
const ROOT = "/w";
const FILE = "/w/a.txt";

const CALLS: FilesCalls = {
  list: async () => ({ kind: "done", value: { entries: [] } }),
  read: async () => ({ kind: "done", value: { kind: "text", content: "one" } }),
  write: async () => ({ kind: "not_connected" }),
  watch: () => ({ ready: Promise.resolve(false), leave: () => {} }),
  reached: () => {},
  status: async () => ({ kind: "not_connected" }),
  readRange: async () => ({ kind: "not_connected" }),
};

function entry(sessions?: readonly Session[]): { entry: EngineLinkEntry; link: FakeLink } {
  const host = new FakeHost(ENGINE);
  host.sessions = [KoeWireFixtures.session(S, { name: "bodega", fullPath: ROOT })];
  if (sessions !== undefined) host.sessions = sessions;
  const link = new FakeLink(host);
  return { entry: { engineId: ENGINE, name: ENGINE, kind: "remote", link }, link };
}

/** Text half typed in Files and in Git over a connected engine; `kept` tells whether each is still there. */
async function rig() {
  const first = entry();
  const entries = new StateValue<readonly EngineLinkEntry[]>([first.entry]);
  const pairings = new StateValue<EnginePairings>(new Map([[ENGINE, "pin-1"]]));
  const client = new ClientStore(entries, undefined, [], undefined, pairings);
  first.link.connect();
  await settle();
  const open = () => filesMemoryOf(client).model(REF, ROOT, () => new FilesModel(ROOT, CALLS));
  const model = open();
  await model.open(FILE);
  model.markModified(FILE);
  model.keep(FILE, { draft: "mine" });
  gitTabMemoryOf(client).of(REF).drafts.typed({
    repoRoot: ROOT,
    file: { path: "a.txt", oldPath: undefined, kind: GitChangeKind.Modified, staged: false, hunks: [] },
    base: { text: "one", version: "1", discarded: false },
    text: "mine",
  });
  const show = async (sessions?: readonly Session[]) => {
    const next = entry(sessions);
    entries.set([next.entry]);
    next.link.connect();
    await settle();
  };
  const kept = () => ({
    files: open().snapshot.open.map((file) => file.draft),
    git: gitTabMemoryOf(client).of(REF).drafts.all.value.map((draft) => draft.text),
  });
  return { ...first, client, model, entries, pairings, show, kept };
}

describe("the unsaved files told to the app", () => {
  /** What `followUnsaved` tells over the rig's client. */
  const told = (r: Awaited<ReturnType<typeof rig>>) => {
    const unsaved = new UnsavedFiles();
    followUnsaved({ client: r.client, unsaved } as unknown as AppContext);
    return unsaved.files;
  };

  it("are those of Files and Git, each once, with their session, until they are saved or closed", async () => {
    const r = await rig();
    const files = told(r);
    expect(files.value).toEqual([{ session: "bodega", path: FILE }]);
    const drafts = gitTabMemoryOf(r.client).of(REF).drafts;
    const [draft] = drafts.all.value;
    drafts.typed({ ...draft!, file: { ...draft!.file, path: "b.txt" } });
    expect(files.value.map((file) => file.path)).toEqual([FILE, "/w/b.txt"]);
    drafts.discard(ROOT, ["a.txt", "b.txt"]);
    expect(files.value, "still edited in Files").toEqual([{ session: "bodega", path: FILE }]);
    r.model.close(FILE);
    expect(files.value).toEqual([]);
  });

  it("keep the name of a session whose engine is hidden, and leave out a session that is gone", async () => {
    const r = await rig();
    const files = told(r);
    r.entries.set([]);
    await settle();
    expect(files.value).toEqual([{ session: "bodega", path: FILE }]);
    await r.show([]);
    expect(files.value).toEqual([]);
  });
});

const MINE = { files: ["mine"], git: ["mine"] };
const NONE = { files: [], git: [] };

describe("what is unsaved on an engine", () => {
  it("stays through a cut", async () => {
    const r = await rig();
    r.link.drop();
    await settle();
    expect(r.kept()).toEqual(MINE);
  });

  it("comes back with an engine hidden and shown again", async () => {
    const r = await rig();
    r.entries.set([]);
    await settle();
    await r.show();
    expect(r.kept()).toEqual(MINE);
  });

  it("goes with its pairing", async () => {
    const r = await rig();
    r.entries.set([]);
    r.pairings.set(new Map());
    await settle();
    expect(r.kept()).toEqual(NONE);
  });

  it("goes when another pairing takes the same id, also while the engine is hidden", async () => {
    const r = await rig();
    r.entries.set([]);
    r.pairings.set(new Map([[ENGINE, "pin-2"]]));
    await r.show();
    expect(r.kept()).toEqual(NONE);
  });
});
