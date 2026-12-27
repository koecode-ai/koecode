/*
 * The app's terminals: a registry per engine of the client, views of the same terminal
 * sharing one subscription, the last one to leave unsubscribing, engines kept apart and forgotten when they leave.
 */
import { StateValue } from "@koe/koewire-client";
import { ClientStore, type EngineLinkEntry, EngineStore } from "@koe/state";
import { FakeHost, FakeLink, Gate, settle } from "@koe/testing";
import { type Frame, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type TerminalFrame, TerminalSlot, type TerminalSink, Terminals } from "../src/index";

const S1 = "5a0e7c1d-0b9e-4f1a-9c2d-3e4f5a6b7c8d";
const encoder = new TextEncoder();
const text = (frames: readonly TerminalFrame[]): string[] =>
  frames.map((f) => (f.kind === "output" ? new TextDecoder().decode(f.bytes) : `<${f.kind}>`));
const out = (data: string, slot: string = TerminalSlot.SHELL): Frame => ({ message: { type: "terminal.out", sessionId: S1, slot, data: encoder.encode(data) } });

class Engine {
  readonly host: FakeHost;
  readonly link: FakeLink;
  constructor(id: string, buffer: string) {
    this.host = new FakeHost(id);
    this.host.terminalBuffers = new Map([[S1, encoder.encode(buffer)]]);
    this.link = new FakeLink(this.host);
    this.link.connect();
  }
  entry(): EngineLinkEntry {
    return { engineId: this.host.engineId, name: this.host.engineId, kind: undefined, link: this.link };
  }
  calls(method: { name: string }): number {
    return this.host.callsOf(method.name).length;
  }
}

async function setUp(): Promise<{ a: Engine; b: Engine; entries: StateValue<readonly EngineLinkEntry[]>; terminals: Terminals }> {
  const a = new Engine("a", "buffer-a");
  const b = new Engine("b", "buffer-b");
  const entries = new StateValue<readonly EngineLinkEntry[]>([a.entry(), b.entry()]);
  const client = new ClientStore(entries, (link) => new EngineStore(link, { os: "linux" }));
  await settle();
  return { a, b, entries, terminals: new Terminals(client) };
}

/** A view that keeps what it painted; `gate` holds its painting. */
function sink(gate?: Gate): TerminalSink & { frames: TerminalFrame[] } {
  const frames: TerminalFrame[] = [];
  return {
    frames,
    async frame(frame) {
      if (gate !== undefined) await gate.opened;
      frames.push(frame);
    },
  };
}

const shell = { sessionId: S1, slot: TerminalSlot.SHELL };

describe("Terminals", () => {
  it("two views of the same terminal share one subscription; the last one to leave unsubscribes", async () => {
    const { a, terminals } = await setUp();
    const first = sink();
    const second = sink();
    const one = terminals.attach("a", shell, first, 80, 24, { take: true });
    await settle();
    a.link.current.stream(out("live"));
    await settle();
    const two = terminals.attach("a", shell, second, 100, 30, { take: true });
    await settle();
    expect(terminals.viewsOf("a", shell)).toBe(2);
    // The joining view opens it again on the same connection: one subscription, the buffer for both.
    expect(text(first.frames)).toEqual(["buffer-a", "live", "<resubscribed>", "buffer-a"]);
    expect(text(second.frames)).toEqual(["<resubscribed>", "buffer-a"]);

    a.link.current.stream(out("both"));
    await settle();
    expect(text(first.frames).at(-1)).toBe("both");
    expect(text(second.frames).at(-1)).toBe("both");

    one?.close();
    await settle();
    expect(a.calls(RpcMethods.TerminalUnsubscribe), "another view still shows it").toBe(0);
    terminals.input("a", shell).type(encoder.encode("x"));
    await settle();
    expect(a.link.current.sent.length, "the remaining view still types").toBe(1);
    two?.close();
    await settle();
    expect(a.calls(RpcMethods.TerminalUnsubscribe)).toBe(1);
    expect(terminals.viewsOf("a", shell)).toBe(0);
  });

  it("the same session id in two engines is two terminals", async () => {
    const { a, b, terminals } = await setUp();
    const onA = sink();
    const onB = sink();
    terminals.attach("a", shell, onA, 80, 24);
    terminals.attach("b", shell, onB, 80, 24);
    await settle();
    a.link.current.stream(out("from a"));
    b.link.current.stream(out("from b"));
    await settle();
    expect(text(onA.frames)).toEqual(["buffer-a", "from a"]);
    expect(text(onB.frames)).toEqual(["buffer-b", "from b"]);
  });

  it("the next frame waits for the views to paint the one before", async () => {
    const { a, terminals } = await setUp();
    const gate = new Gate();
    const slow = sink(gate);
    terminals.attach("a", shell, slow, 80, 24);
    await settle();
    a.link.current.stream(out("one"));
    a.link.current.stream(out("two"));
    await settle();
    expect(slow.frames).toEqual([]);
    gate.open();
    await settle();
    expect(text(slow.frames)).toEqual(["buffer-a", "one", "two"]);
  });

  it("an engine that leaves the registry takes its terminals with it", async () => {
    const { a, b, entries, terminals } = await setUp();
    const view = sink();
    terminals.attach("b", shell, view, 80, 24);
    await settle();
    entries.set([a.entry()]);
    await settle();
    expect(terminals.viewsOf("b", shell)).toBe(0);
    expect(terminals.registry("b")).toBeUndefined();
    terminals.input("b", shell).type(encoder.encode("gone"));
    await settle();
    expect(b.link.current.sent, "nothing goes to an engine that left").toEqual([]);
    expect(terminals.attach("b", shell, sink(), 80, 24)).toBeUndefined();
  });
});
