/*
 * The permission the agent waits on, in the work thread: where
 * the rule puts it (where its call is, or at the end without its call), also before its
 * entry arrives (`threadEntries`); a button per option with the agent's names, else Permitir, Siempre and
 * Rechazar; what a button sends; and, answered, its call's step with the option's name in
 * grey. Over the app's window and its fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type ChatEntry, type PermissionEntry, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page, requestIdOf } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type ChatItem, type ChatPermission, type ChatTool, KoeValue, type PendingPermission, type PermissionOption, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_WEB, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { SESSION_PERMISSION_ENTRY_ID, permissionCardBlockId, threadBlocks, threadEntries } from "../src/chat/chatThread";
import { sessionsFeature } from "../src/index";

afterEach(cleanup);

const es = createTexts("es").t;
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const START = Date.UTC(2026, 11, 15, 9, 33);

const NAMED: PermissionOption[] = [
  { optionId: "once", kind: "allow_once", name: "Permitir una vez" },
  { optionId: "always", kind: "allow_always", name: "Permitir siempre" },
  { optionId: "reject", kind: "reject_once", name: "Rechazar" },
];

const user = (id: string, ts: number): ChatItem => KoeWire.userItem(id, ts, "Instala msw", { sessionId: S_WEB });
function tool(id: string, ts: number, fields: Partial<ChatTool>): ChatItem {
  return { ...KoeWire.item(id, 1, ts, "tool", { sessionId: S_WEB }), tool: { toolUseId: id, name: "Tool", state: "succeeded", ...fields } };
}
const command = (text: string) => new Map([["command", KoeValue.str(text)]]);
function permissionItem(toolUseId: string, ts: number, rev: number, fields: Partial<ChatPermission> = {}): ChatItem {
  return {
    ...KoeWire.item(`perm-${toolUseId}`, rev, ts, "permission", { sessionId: S_WEB }),
    permission: { requestId: requestIdOf(toolUseId), tool: "Bash", message: KoeWireFixtures.permissionMessage("npm install -D msw"), toolUseId, ...fields },
  };
}
function pending(toolUseId: string, options?: PermissionOption[]): PendingPermission {
  return { ...KoeWireFixtures.permission("Bash", toolUseId, "npm install -D msw", true), ...(options === undefined ? {} : { options }) };
}
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

async function emit(m: Mounted, ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
  act(() => {
    for (const frame of frames) m.engines.own.link.current.emit(frame);
  });
  await m.settle();
}

/** The window with web main's chat open on `items`. */
async function chatWith(items: ChatItem[]): Promise<{ m: Mounted; chat: () => HTMLElement }> {
  const m = await mount({ features: [sessionsFeature], engines: await twoEngines() });
  m.engines.own.host.history = (sessionId) => (sessionId === S_WEB ? page(items) : page([]));
  act(() => m.app.navigation.select(WEB));
  await m.settle();
  return { m, chat: () => one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"] .koe-chat-list`) };
}

const answers = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer));
const cardsOf = (list: HTMLElement): HTMLElement[] => all(list, ".koe-thread-permission");
const before = (a: Element, b: Element): boolean => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;

describe("ChatThreadPermissionTest, the rule", () => {
  const S = "0b6f3c6e-6a43-4d8e-9a43-3f1d2c7a9e01";
  const base = (id: string, ts: number) => ({ id, sessionId: S, rev: 1, ts });
  const call = (id: string, ts: number): ChatEntry => ({ ...base(id, ts), kind: "tool", tool: { toolUseId: id, name: "Bash", state: "running" } });
  const entry = (toolUseId: string | undefined, outcome?: ChatPermission["outcome"], requestId = requestIdOf(toolUseId ?? "none")): PermissionEntry => ({
    ...base(`perm-${toolUseId ?? "none"}`, 3_000),
    kind: "permission",
    permission: { requestId, tool: "Bash", message: KoeWireFixtures.permissionMessage("?"), ...(toolUseId === undefined ? {} : { toolUseId }), ...(outcome === undefined ? {} : { outcome }) },
  });
  const request = (toolUseId: string | undefined) => ({ requestId: requestIdOf(toolUseId ?? "none"), toolUseId, tool: "Bash", message: KoeWireFixtures.permissionMessage("?"), options: undefined });
  const prompt: ChatEntry = { ...base("u1", 1_000), kind: "user", text: "hola", voice: false, delivery: "delivered", deviceName: undefined };

  it("adds the session's request as an entry until the engine's arrives; leaves the entries when the chat has it", () => {
    const entries = [prompt, call("x1", 2_000)];
    expect(threadEntries(entries, null, S, 9_000)).toBe(entries);
    const added = threadEntries(entries, request("x1"), S, 9_000);
    expect(added.slice(0, 2)).toEqual(entries);
    expect(added[2]).toMatchObject({ id: SESSION_PERMISSION_ENTRY_ID, sessionId: S, ts: 2_000, kind: "permission", permission: { tool: "Bash", toolUseId: "x1" } });
    // An empty chat: its time is now.
    expect(threadEntries([], request(undefined), S, 9_000)[0]?.ts).toBe(9_000);

    // The chat has its pending entry (the same request, whether or not it names its call): as they are.
    for (const has of [entry("x1"), entry(undefined, undefined, requestIdOf("x1"))]) {
      const withEntry = [...entries, has];
      expect(threadEntries(withEntry, request("x1"), S, 9_000)).toBe(withEntry);
    }
    // An answered entry, or another request's, is not the one that waits.
    expect(threadEntries([...entries, entry("x1", "allowed")], request("x1"), S, 9_000)).toHaveLength(4);
    expect(threadEntries([...entries, entry("x9")], request("x1"), S, 9_000)).toHaveLength(4);
  });

  it("the rule puts the added request where its call is, or at the end without it; the card goes in the last pending block while the session waits", () => {
    const entries = [prompt, call("x1", 2_000)];
    const atCall = threadBlocks(threadEntries(entries, request("x1"), S, 9_000), true);
    expect(atCall.map((block) => block.block)).toEqual(["user", "permission"]);
    expect(atCall[1]).toMatchObject({ id: SESSION_PERMISSION_ENTRY_ID, call: { id: "x1" } });
    expect(permissionCardBlockId(atCall, true)).toBe(SESSION_PERMISSION_ENTRY_ID);
    expect(permissionCardBlockId(atCall, false)).toBeNull();

    const atEnd = threadBlocks(threadEntries(entries, request("toolu_z"), S, 9_000), true);
    expect(atEnd.map((block) => block.block)).toEqual(["user", "steps", "permission"]);
    expect(atEnd[2]).toMatchObject({ id: SESSION_PERMISSION_ENTRY_ID, call: null });
    expect(permissionCardBlockId(threadBlocks(entries, false), true)).toBeNull();
  });
});

describe("ChatThreadPermissionTest, the card", () => {
  it("an edit whose diff the engine cut says so before it is approved", async () => {
    const hunks = [{ oldStart: 1, oldLines: 0, newStart: 1, newLines: 1, lines: ["+const port = 5432;"] }];
    const { m, chat } = await chatWith([
      user("u1", START),
      tool("x1", START + 2_000, { name: "Edit", kind: "edit", state: "running", diff: { filePath: "src/db.ts", isNewFile: false, truncated: true, hunks } }),
      permissionItem("x1", START + 3_000, 1, { tool: "Edit" }),
    ]);
    await emit(m, KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: pending("x1") })));
    expect(cardsOf(chat()).map((card) => textsOf(card, '[data-field="diff-truncated"]'))).toEqual([[es("thread_diff_truncated")]]);
  });

  it("an ACP request is a card where its call is, with the agent's options by name; a button sends its option_id; answered, the call's step shows its name in grey", async () => {
    const { m, chat } = await chatWith(
      [
        user("u1", START),
        tool("r1", START + 1_000, { name: "Read", kind: "read", locations: [{ path: "package.json" }] }),
        tool("x1", START + 2_000, { name: "npm install", kind: "execute", state: "running", input: command("npm install -D msw") }),
        permissionItem("x1", START + 3_000, 1, { options: NAMED }),
      ],
    );
    await emit(m, KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: pending("x1", NAMED) })));
    const [card, ...others] = cardsOf(chat());
    expect(others).toEqual([]);
    if (card === undefined) throw new Error("no card");
    expect(card.dataset.permissionCard).toBe("perm-x1");
    // It takes its call's place, after the steps before it.
    expect(all(chat(), '[data-step="x1"]')).toEqual([]);
    expect(before(one(chat(), '[data-step="group-r1"]'), card)).toBe(true);
    expect(textsOf(card, ".koe-thread-permission-title")).toEqual([es("thread_permission_run_command")]);
    expect(textsOf(card, ".koe-thread-permission-command")).toEqual(["$ npm install -D msw"]);
    expect(one(card, ".koe-prompt-icon").getAttribute("data-icon")).toBe("exclamationmark.shield");
    const buttons = all(card, "[data-option]");
    expect(buttons.map((button) => [button.textContent, button.dataset.variant, button.dataset.style])).toEqual([
      ["Permitir una vez", "primary", "primary"],
      ["Permitir siempre", "default", "plain"],
      ["Rechazar", "default", "reject"],
    ]);

    fireEvent.click(one(card, '[data-option="always"]'));
    await m.settle();
    expect(answers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("x1"), decision: "allow_always", optionId: "always" }]);
    // On its way: no second answer.
    expect(all(cardsOf(chat())[0] ?? card, "[data-option]").every((button) => (button as HTMLButtonElement).disabled)).toBe(true);

    // The engine takes it: the request closes, its entry comes back answered.
    await emit(
      m,
      KoeWire.chat(permissionItem("x1", START + 3_000, 2, { options: NAMED, outcome: "allowed_always", optionId: "always" })),
      KoeWire.upsert(web(3, { activity: "working" })),
    );
    expect(cardsOf(chat())).toEqual([]);
    expect(textsOf(one(chat(), '[data-step="x1"]'), ".koe-thread-answer")).toEqual(["Permitir siempre"]);
  });

  it("a request without an entry nor options is placed by the rule where its call is, with Permitir, Siempre and Rechazar; a button sends the option of its kind", async () => {
    const { m, chat } = await chatWith([
      user("u1", START),
      tool("r1", START + 1_000, { name: "Read", input: new Map([["file_path", KoeValue.str("package.json")]]) }),
      tool("x1", START + 2_000, { name: "Bash", state: "running", input: command("npm install -D msw") }),
    ]);
    await emit(m, KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: pending("x1") })));
    const card = one(chat(), ".koe-thread-permission");
    expect(card.dataset.permissionCard).toBe(SESSION_PERMISSION_ENTRY_ID);
    expect(all(chat(), '[data-step="x1"]')).toEqual([]);
    expect(before(one(chat(), '[data-step="r1"]'), card)).toBe(true);
    // A call without kind: «Permiso requerido» with the tool and what the agent asks.
    expect(textsOf(card, ".koe-thread-permission-title")).toEqual([es("permission_required")]);
    expect(textsOf(card, ".koe-thread-permission-tool")).toEqual(["Bash"]);
    expect(textsOf(card, ".koe-prompt-message")).toEqual(["npm install -D msw"]);
    expect(all(card, "[data-option]").map((button) => [button.textContent, button.dataset.style])).toEqual([
      [es("allow"), "primary"],
      [es("always"), "plain"],
      [es("deny"), "reject"],
    ]);
    // No tooltip: «Siempre» says the same as on the Apple apps and Android.
    expect(all(card, "[data-option]").map((button) => button.getAttribute("title"))).toEqual([null, null, null]);
    fireEvent.click(one(card, '[data-kind="reject_once"]'));
    await m.settle();
    expect(answers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("x1"), decision: "deny", optionId: "reject_once" }]);
  });

  it("a request without its call goes at the end of the thread; the same unnamed option sends its option_id", async () => {
    const { m, chat } = await chatWith([user("u1", START), tool("r1", START + 1_000, { name: "Read", kind: "read" })]);
    await emit(m, KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: pending("toolu_z") })));
    const card = one(chat(), ".koe-thread-permission");
    expect(card.dataset.permissionCard).toBe(SESSION_PERMISSION_ENTRY_ID);
    const blocks = all(chat(), "[data-block]");
    expect(blocks[blocks.length - 1]).toBe(card);
    fireEvent.click(one(card, '[data-kind="allow_once"]'));
    await m.settle();
    expect(answers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("toolu_z"), decision: "allow", optionId: "allow_once" }]);
  });

  it("a pending entry the session no longer waits on (its answer on its way) draws no card", async () => {
    const { m, chat } = await chatWith(
      [user("u1", START), tool("x1", START + 1_000, { kind: "execute", state: "running", input: command("npm test") }), permissionItem("x1", START + 2_000, 1, { options: NAMED })],
    );
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    expect(cardsOf(chat())).toEqual([]);
  });
});
