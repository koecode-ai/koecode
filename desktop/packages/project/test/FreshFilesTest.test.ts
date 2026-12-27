/*
 * An open file that stays up to date, over the fake engine and the app's own calls: the file on screen is watched and
 * then read, whoever writes it and without a repository; text not saved is never touched and is saved only over the
 * version it was typed over; and the watch comes back after the engine drops it and on each connection.
 */
import { StateValue } from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, EngineStore, sessionRef } from "@koe/state";
import { FakeHost, FakeLink, FakeRpcError, Gate, KoeWire, KoeWireFixtures, settle } from "@koe/testing";
import { type RpcMethod, RpcMethods as M } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { FilesModel, filesCalls } from "../src/index";
import { FakeFiles, fakeVersion, installFiles } from "../src/testing/index";

const ENGINE = "engine-1";
const S = "6f9619ff-8b86-d011-b42d-00c04fc964ff";
const ROOT = "/w";
const A = "/w/a.txt";
const B = "/w/b.txt";
const OUTSIDE = "/tmp/plan.md";

async function rig(o: { fresh?: boolean } = {}) {
  const host = new FakeHost(ENGINE);
  if (o.fresh !== false) host.capabilities = new Set(["files_watch"]);
  host.sessions = [KoeWireFixtures.session(S, { fullPath: ROOT })];
  const link = new FakeLink(host);
  const files = installFiles(host, new FakeFiles().seed({ [A]: "one", [B]: "b", [OUTSIDE]: "# Plan" }), o.fresh === false ? undefined : link);
  files.versioned = o.fresh !== false;
  const store = new EngineStore(link, { os: "linux" });
  const client = new ClientStore(new StateValue([{ engineId: ENGINE, name: ENGINE, kind: undefined, link }]), () => store);
  link.connect();
  await settle();
  const model = new FilesModel(ROOT, filesCalls({ client, dispatcher: new ClientDispatcher(client) }, sessionRef(ENGINE, S)));
  await model.start();
  host.calls.length = 0;
  const file = (path = A) => model.snapshot.open.find((open) => open.path === path)!;
  const text = (path = A) => {
    const { view } = file(path);
    return view.kind === "text" ? view.saved : view.kind;
  };
  const type = async (content: string, path = A) => {
    model.markModified(path);
    model.keep(path, { draft: content });
  };
  return { host, link, files, model, file, text, type };
}
type Rig = Awaited<ReturnType<typeof rig>>;

const count = (r: Rig, method: RpcMethod<unknown, unknown>) => r.host.callsOf(method).length;
const order = (r: Rig) => r.host.calls.map((call) => call.method).filter((name) => name.startsWith("files.") && name !== M.FilesList.name);
const versions = (r: Rig) => r.host.callsOf(M.FilesWrite).map((call) => call.paramsOf(M.FilesWrite).ifVersion);

describe("FreshFilesTest", () => {
  it("the file on screen is watched and then read, once, and shows what another program writes", async () => {
    const r = await rig();
    await r.model.open(A);
    expect(order(r)).toEqual([M.FilesWatch.name, M.FilesRead.name]);
    r.files.change(A, "two");
    await settle();
    expect([r.text(), r.file().reloads]).toEqual(["two", 1]);
    r.files.change(A, undefined);
    await settle();
    expect(r.text()).toBe("unreadable");
    r.files.change(A, "back");
    await settle();
    expect(r.text()).toBe("back");
  });

  it("only the file on screen is watched, and each watch gets its unwatch; coming back reads what changed", async () => {
    const r = await rig();
    await r.model.open(A);
    await r.model.open(B);
    expect(r.files.watches.map((w) => w.path)).toEqual([B]);
    r.files.change(A, "two");
    await settle();
    expect(r.text()).toBe("one");
    await r.model.activate(A);
    expect(r.text()).toBe("two");
    r.model.hide();
    await settle();
    expect(r.files.watches).toEqual([]);
    expect(count(r, M.FilesUnwatch)).toBe(count(r, M.FilesWatch));
    r.files.change(A, "three");
    await r.model.start();
    expect(r.text()).toBe("three");
    r.model.close(A);
    r.model.close(B);
    await settle();
    expect(r.files.watches).toEqual([]);
  });

  it("a file outside the folder that the agent opened is followed too", async () => {
    const r = await rig();
    r.files.opened.add(OUTSIDE);
    await r.model.open(OUTSIDE, { read: { kind: "text", content: "# Plan", version: fakeVersion("# Plan") } });
    r.files.change(OUTSIDE, "# Plan 2");
    await settle();
    expect(r.text(OUTSIDE)).toBe("# Plan 2");
  });

  it("a change told while the file is read is read after it", async () => {
    const r = await rig();
    await r.model.open(A);
    const gate = new Gate();
    r.host.gates.set(M.FilesRead.name, gate);
    r.files.change(A, "two");
    await settle();
    r.files.change(A, "three");
    r.files.change(A, "four");
    await settle();
    r.host.gates.delete(M.FilesRead.name);
    gate.open();
    await settle();
    expect(r.text()).toBe("four");
    expect(count(r, M.FilesRead), "the first, the one under way and one more").toBe(3);
  });

  it("text not saved stays, and is saved over the version it was typed over: the change is asked about, and «Sobrescribir» writes", async () => {
    const r = await rig();
    await r.model.open(A);
    await r.type("mine");
    r.files.change(A, "theirs");
    await settle();
    expect([r.text(), r.file().dirty, r.file().draft]).toEqual(["one", true, "mine"]);

    expect(await r.model.save(A, "mine")).toBe(false);
    expect([r.file().conflict, r.file().saveError, r.file().dirty, r.file().draft]).toEqual([true, undefined, true, "mine"]);
    expect(r.files.text(A)).toBe("theirs");
    r.model.keepEditing(A);
    expect([r.file().conflict, r.file().draft]).toEqual([undefined, "mine"]);

    expect(await r.model.save(A, "mine", { overwrite: true })).toBe(true);
    expect(versions(r)).toEqual([fakeVersion("one"), undefined]);
    expect([r.files.text(A), r.text(), r.file().dirty]).toEqual(["mine", "mine", false]);
    await r.type("mine 2");
    expect(await r.model.save(A, "mine 2"), "over what the last save left").toBe(true);
  });

  it("what was typed over a text that a later one was about to replace is saved over the one it was typed over", async () => {
    const r = await rig();
    await r.model.open(A);
    const held = r.file().base;
    r.files.change(A, "theirs");
    await settle();
    expect(r.text()).toBe("theirs");
    r.model.markModified(A, held);
    expect(await r.model.save(A, "one!")).toBe(false);
    expect([versions(r), r.file().conflict, r.files.text(A)]).toEqual([[fakeVersion("one")], true, "theirs"]);
  });

  it("what the editor has not said yet is not replaced either", async () => {
    const r = await rig();
    await r.model.open(A);
    const detach = r.model.attachEditor((path, saved) => path === A && saved === "one");
    r.files.change(A, "theirs");
    await settle();
    expect(r.text()).toBe("one");
    await r.type("one!");
    expect(await r.model.save(A, "one!")).toBe(false);
    expect(r.file().conflict).toBe(true);
    detach();
  });

  it("saves of one file go one at a time, each over the one before, and only the newest waits", async () => {
    const r = await rig();
    await r.model.open(A);
    const gate = new Gate();
    r.host.gates.set(M.FilesWrite.name, gate);
    await r.type("1");
    const first = r.model.save(A, "1");
    await r.type("2");
    void r.model.save(A, "2");
    await r.type("3");
    const last = r.model.save(A, "3");
    await settle();
    expect(count(r, M.FilesWrite)).toBe(1);
    gate.open();
    expect([await first, await last]).toEqual([true, true]);
    expect(r.files.writes.map((w) => w.content)).toEqual(["1", "3"]);
    expect(versions(r)).toEqual([fakeVersion("one"), fakeVersion("1")]);
    expect([r.file().dirty, r.text()]).toEqual([false, "3"]);
    expect(await r.model.save(A, "3"), "nothing typed, nothing to write").toBe(false);
  });

  it("a file closed while it is saved and opened again is not touched by that save, and the next one waits for it", async () => {
    const r = await rig();
    await r.model.open(A);
    const gate = new Gate();
    r.host.gates.set(M.FilesWrite.name, gate);
    await r.type("1");
    void r.model.save(A, "1");
    r.model.close(A);
    await r.model.open(A);
    await r.type("2");
    const second = r.model.save(A, "2");
    await settle();
    expect(count(r, M.FilesWrite)).toBe(1);
    gate.open();
    expect(await second).toBe(false);
    expect([r.file().conflict, r.file().draft, r.files.text(A)]).toEqual([true, "2", "1"]);
  });

  it("an outside file that is gone is not created: the reason shows and the text stays", async () => {
    const r = await rig();
    r.files.opened.add(OUTSIDE);
    await r.model.open(OUTSIDE);
    await r.type("mine", OUTSIDE);
    r.files.change(OUTSIDE, undefined);
    await settle();
    expect(await r.model.save(OUTSIDE, "mine")).toBe(false);
    expect(r.file(OUTSIDE)).toMatchObject({ saveError: { kind: "failed", error: { code: "not_found" } }, conflict: undefined, dirty: true, draft: "mine" });
  });

  it("a watch the engine drops is asked again without an unwatch, and then the file is read", async () => {
    const r = await rig();
    await r.model.open(A);
    r.files.seed({ [A]: "two" });
    r.host.calls.length = 0;
    r.files.endWatch(A);
    await settle();
    expect(order(r)).toEqual([M.FilesWatch.name, M.FilesRead.name]);
    expect(r.text()).toBe("two");
  });

  it("refused again, it is asked once the file can be read", async () => {
    const r = await rig();
    await r.model.open(A);
    r.files.refuseWatches = new FakeRpcError("not_found");
    r.files.seed({});
    r.files.endWatch(A);
    await settle();
    expect([r.text(), r.files.watches.length]).toEqual(["unreadable", 0]);
    r.files.refuseWatches = undefined;
    r.files.seed({ [A]: "back" });
    await r.model.refresh();
    await settle();
    expect([r.text(), r.files.watches.length]).toEqual(["back", 1]);
    r.files.change(A, "again");
    await settle();
    expect(r.text()).toBe("again");
  });

  it("the end of a watch that comes before the answer to the next one is not lost", async () => {
    const r = await rig();
    await r.model.open(A);
    const gate = new Gate();
    r.host.gates.set(M.FilesWatch.name, gate);
    r.files.endWatch(A);
    await settle();
    r.link.current.stream(KoeWire.event({ type: "files.changed", sessionId: S, path: A, ended: true }));
    await settle();
    expect(count(r, M.FilesWatch)).toBe(2);
    gate.open();
    await settle();
    expect(count(r, M.FilesWatch)).toBe(3);
    expect(count(r, M.FilesUnwatch)).toBe(0);
  });

  it("each connection watches the file again and reads it", async () => {
    const r = await rig();
    await r.model.open(A);
    r.link.drop();
    await settle();
    r.files.seed({ [A]: "two" });
    r.link.connect();
    await settle();
    expect([r.text(), r.files.watches.length]).toEqual(["two", 1]);
  });

  it("an engine without `files_watch` is not asked to watch, and with no version known the user is asked before writing over the file", async () => {
    const r = await rig({ fresh: false });
    await r.model.open(A);
    await r.type("mine");
    expect(await r.model.save(A, "mine")).toBe(false);
    expect([r.file().conflict, r.file().dirty, r.file().draft, r.files.text(A)]).toEqual([true, true, "mine", "one"]);
    expect(await r.model.save(A, "mine", { overwrite: true })).toBe(true);
    expect(order(r)).toEqual([M.FilesRead.name, M.FilesWrite.name]);
    expect(versions(r)).toEqual([undefined]);
  });
});
