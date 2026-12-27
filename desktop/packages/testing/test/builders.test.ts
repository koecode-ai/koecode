import { Session, decodeFrame, encodeFrame } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { KoeWire, KoeWireFixtures, defined, page } from "../src/index";

describe("KoeWire builders", () => {
  it("builds a session with the defaults of the state tests, and without absent fields", () => {
    const session = KoeWire.session();

    expect(session).toEqual({
      id: KoeWire.S1,
      rev: 1,
      name: "koecode",
      kind: "agent",
      projectId: KoeWire.P1,
      path: "~/koecode",
      fullPath: "/Users/dev/koecode",
      sortOrder: 0,
      isOrchestrator: false,
      status: "running",
      activity: "idle",
      activeSubagentIds: [],
      holdingPeerMessage: false,
    });
    expect("pendingPermission" in session).toBe(false);
    expect("projectId" in KoeWire.session({ projectId: null })).toBe(false);
    expect(Session.fromValue(Session.toValue(session))).toEqual(session);
  });

  it("gives each event the next seq unless told", () => {
    const first = KoeWire.upsert(KoeWire.session());
    const second = KoeWire.removed(KoeWire.S2);
    const patch = KoeWire.patch(2, { name: "renamed" }, { unset: ["current_tool"], seq: 7 });

    expect(second.seq).toBe(first.seq! + 1);
    expect(patch).toEqual({ seq: 7, message: { type: "session.patch", sessionId: KoeWire.S1, rev: 2, changes: { name: "renamed" }, unset: ["current_tool"] } });
    expect("unset" in KoeWire.patch(3, {}).message).toBe(false);
  });

  it("builds chat items of each kind that survive the wire", () => {
    const items = [
      KoeWire.userItem("u1", 1, "hola", { delivery: "delivered" }),
      KoeWire.assistantItem("a1", 2, "hello"),
      KoeWire.toolItem("toolu_1", 3, "running", 1),
      KoeWire.toolItem("toolu_1", 3, "succeeded", 2, { primaryInfo: "go test ./..." }),
      KoeWire.permissionItem("toolu_2", 4, 1),
      KoeWire.permissionItem("toolu_2", 4, 2, "allowed"),
      KoeWire.statusItem("s1", 5, "cancelled"),
    ];

    for (const item of items) {
      const decoded = decodeFrame(encodeFrame(KoeWire.chat(item)));
      expect(decoded).toMatchObject({ ok: true, frame: { message: { type: "chat.upsert", item } } });
      expect(decoded.ok && decoded.frame.decodeError).toBeUndefined();
    }
    expect(items[0]).toMatchObject({ kind: "user", sessionId: KoeWire.S1, user: { text: "hola", voice: false, delivery: "delivered" } });
    expect(items[4]).toMatchObject({ id: "perm-toolu_2", permission: { tool: "Bash", message: { code: "permission_run" } } });
  });

  it("builds the pending permission and the project of the fixtures", () => {
    expect(KoeWire.permission()).toEqual({
      requestId: "request-toolu_01ABC",
      toolUseId: "toolu_01ABC",
      tool: "Bash",
      message: KoeWireFixtures.permissionMessage("rm -rf build/"),
      allowAlways: true,
    });
    expect(KoeWire.project()).toEqual({ id: KoeWire.P1, rev: 1, name: "KoeCode", color: "#E8743B", icon: "folder" });
    expect(KoeWireFixtures.session("s", { pending: KoeWire.permission(), awaitingSince: 5 })).toMatchObject({ name: "s", path: "~/s", awaitingReplySince: 5 });
  });

  it("builds a chat page whose cursor is its last item", () => {
    const a = KoeWire.assistantItem("a", 1, "x");
    const b = KoeWire.assistantItem("b", 2, "y");
    expect(page([a, b])).toEqual({ items: [a, b], hasMore: false, cursor: "b" });
    expect(page([a], { hasMore: true, cursor: "c9" })).toEqual({ items: [a], hasMore: true, cursor: "c9" });
    expect(page([])).toEqual({ items: [], hasMore: false });
    expect(defined<{ a: number; b?: string }>({ a: 1, b: undefined })).toEqual({ a: 1 });
  });
});
