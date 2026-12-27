/*
 * The terminal view, over the window's test doubles with the fake
 * engine's `terminal.*` (`installTerminals`) and xterm.js's headless parser in place of the screen.
 */
import { CallError, OWN_ENGINE_ID } from "@koe/koewire-client";
import { noticesOf, setSessionWebOpener } from "@koe/sessions";
import { AppProvider } from "@koe/shell";
import { Gate, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Frame, type RpcErrorCode, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { REMOTE, SHARED, buildApp, one } from "../../shell/test/support";
import { MAX_INPUT_CHUNK_BYTES, RESIZE_SETTLE_MS, type TerminalSystem, TerminalView, type TerminalViewProps, projectFeature, setTerminalEnvironment, terminalsOf } from "../src/index";
import { FakeTerminal, FakeTerminals, HeadlessEmulator, ManualTimers, OtherDevice, installTerminals } from "../src/testing/index";

const es = createTexts("es").t;
const decoder = new TextDecoder();

/** jsdom has no ResizeObserver: this one is fired by the test (a window resized, a divider moved). */
class TestResizeObserver {
  static readonly all = new Set<TestResizeObserver>();
  private readonly callback: () => void;
  constructor(callback: () => void) {
    this.callback = callback;
  }
  observe(): void {
    TestResizeObserver.all.add(this);
  }
  disconnect(): void {
    TestResizeObserver.all.delete(this);
  }
  unobserve(): void {}
  static fire(): void {
    for (const observer of TestResizeObserver.all) observer.callback();
  }
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", TestResizeObserver);
});

afterEach(() => {
  cleanup();
  TestResizeObserver.all.clear();
  vi.unstubAllGlobals();
});

class TestSystem implements TerminalSystem {
  readonly copied: string[] = [];
  readonly opened: string[] = [];
  clipboard = "";
  pictures: File[] = [];
  async copy(text: string): Promise<void> {
    this.copied.push(text);
  }
  async paste(): Promise<string> {
    return this.clipboard;
  }
  async images(): Promise<File[]> {
    return this.pictures;
  }
  async open(url: string): Promise<void> {
    this.opened.push(url);
  }
}

interface Rig {
  readonly built: Awaited<ReturnType<typeof buildApp>>;
  readonly own: FakeTerminals;
  readonly remote: FakeTerminals;
  readonly shell: FakeTerminal;
  readonly emulator: HeadlessEmulator;
  readonly system: TestSystem;
  /** What went to a session's Web tab (the project feature's opener's double): `engine/session url`. */
  readonly webOpened: string[];
  readonly container: HTMLElement;
  readonly closed: string[];
  readonly failed: string[];
  settle(): Promise<void>;
  /** The view's size changes to `cols`×`rows` (undefined: hidden) and the observer fires. */
  relayout(size: { cols: number; rows: number } | undefined): Promise<void>;
  /** Moves the clock and lets everything run. */
  wait(ms: number): Promise<void>;
  callsOf(method: { name: string }, engine?: "own" | "remote"): number;
  sentIn(): Uint8Array[];
}

const SHELL = { sessionId: SHARED, slot: "shell" };

async function setUp(o: { fits?: { cols: number; rows: number } | undefined; keyboard?: "mac" | "pc"; engineId?: string; buffer?: string; props?: Partial<TerminalViewProps>; gate?: Gate; refuse?: RpcErrorCode; before?: (shell: FakeTerminal) => void; beforeOwn?: (own: FakeTerminals) => void; beforeRemote?: (remote: FakeTerminals) => void } = {}): Promise<Rig> {
  const built = await buildApp({ features: [projectFeature] });
  const own = installTerminals(built.engines.own.host, new FakeTerminals());
  const remote = installTerminals(built.engines.remote.host, new FakeTerminals());
  const shell = own.open(SHARED, "shell", o.buffer ?? "$ ");
  remote.open(SHARED, "shell", "remote$ ");
  o.before?.(shell);
  o.beforeOwn?.(own);
  o.beforeRemote?.(remote);
  const emulator = new HeadlessEmulator();
  if ("fits" in o) emulator.fits = o.fits;
  const system = new TestSystem();
  const timers = new ManualTimers();
  setTerminalEnvironment(built.app.client, { emulator: () => emulator, system, keyboard: o.keyboard ?? "pc", timers });
  const webOpened: string[] = [];
  setSessionWebOpener(built.app.client, async (ref, url) => {
    webOpened.push(`${ref.engineId}/${ref.sessionId} ${url}`);
    return { kind: "done", value: {} };
  });
  if (o.refuse !== undefined) built.engines.own.host.failing.set(RpcMethods.TerminalSubscribe.name, o.refuse);
  if (o.gate !== undefined) built.engines.own.host.gates.set(RpcMethods.TerminalSubscribe.name, o.gate);
  const closed: string[] = [];
  const failed: string[] = [];
  const { container } = render(
    <AppProvider app={built.app}>
      <TerminalView
        engineId={o.engineId ?? OWN_ENGINE_ID}
        terminalKey={SHELL}
        onClosed={(reason) => closed.push(reason)}
        onFailed={(error) => failed.push(error.code ?? error.kind)}
        {...o.props}
      />
    </AppProvider>,
  );
  // The stores and fakes run on promises; xterm.js parses on a timer of its own: until both are done.
  const run = () =>
    act(async () => {
      await settle();
      while (emulator.writing > 0) {
        await new Promise((resolve) => setTimeout(resolve, 0));
        await settle();
      }
    });
  await run();
  return {
    built,
    own,
    remote,
    shell,
    emulator,
    system,
    webOpened,
    container,
    closed,
    failed,
    settle: run,
    async relayout(size) {
      emulator.fits = size;
      act(() => TestResizeObserver.fire());
      await run();
    },
    async wait(ms) {
      act(() => timers.advance(ms));
      await run();
    },
    callsOf: (method, engine = "own") => built.engines[engine].host.callsOf(method.name).length,
    sentIn: () =>
      built.engines.own.link.current.sent.flatMap((frame: Frame) => (frame.message.type === "terminal.in" ? [frame.message.data] : [])),
  };
}

const notices = (r: Rig): string[] => [...r.container.querySelectorAll("[data-notice]")].map((e) => e.textContent ?? "");
const phase = (r: Rig): string | null => one(r.container, ".koe-terminal").dataset.phase ?? null;
const viewport = (r: Rig): HTMLElement => one(r.container, ".koe-terminal-viewport");
const typed = (terminal: FakeTerminal): string => decoder.decode(terminal.typed());

describe("TerminalViewTest", () => {
  it("opens with terminal.subscribe at the view's size, taking nothing, says «Cargando terminal…» until the buffer, then paints each terminal.out in order", async () => {
    const gate = new Gate();
    const r = await setUp({ gate, buffer: "hola\r\n$ " });
    const subscribes = r.built.engines.own.host.callsOf(RpcMethods.TerminalSubscribe).map((call) => call.paramsOf(RpcMethods.TerminalSubscribe));
    expect(subscribes).toEqual([{ sessionId: SHARED, slot: "shell", cols: 100, rows: 30, resume: true }]);
    expect(phase(r)).toBe("loading");
    expect(one(r.container, "[data-loading]").textContent).toBe(es("loading_terminal"));

    gate.open();
    await r.settle();
    expect(phase(r)).toBe("live");
    expect(r.container.querySelector("[data-loading]")).toBeNull();
    expect(r.emulator.lines()).toEqual(["hola", "$"]);
    expect(r.emulator.size).toEqual({ cols: 100, rows: 30 });
    expect(r.shell.snapshot()).toMatchObject({ driverClientId: `c-${OWN_ENGINE_ID}`, cols: 100, rows: 30 });

    act(() => r.shell.write("uno\r\n"));
    act(() => r.shell.write("dos"));
    await r.settle();
    expect(r.emulator.lines()).toEqual(["hola", "$ uno", "dos"]);
  });

  it("paints ANSI, 256 colours, true colour, the alternate screen and keeps the history", async () => {
    const r = await setUp({ buffer: "" });
    act(() => r.shell.write("\u001b[31mR\u001b[38;5;196mP\u001b[38;2;1;2;3mT\u001b[0m\r\n"));
    await r.settle();
    const line = r.emulator.terminal.buffer.active.getLine(0)!;
    const red = line.getCell(0)!;
    const palette = line.getCell(1)!;
    const rgb = line.getCell(2)!;
    expect([red.getChars(), red.isFgPalette(), red.getFgColor()]).toEqual(["R", true, 1]);
    expect([palette.getChars(), palette.isFgPalette(), palette.getFgColor()]).toEqual(["P", true, 196]);
    expect([rgb.getChars(), rgb.isFgRGB(), rgb.getFgColor()]).toEqual(["T", true, (1 << 16) | (2 << 8) | 3]);

    // A full-screen program (Claude Code's TUI, vim) on the alternate screen; leaving it brings the shell back.
    act(() => r.shell.write("\u001b[?1049h\u001b[Hpantalla alternativa"));
    await r.settle();
    expect(r.emulator.terminal.buffer.active.type).toBe("alternate");
    expect(r.emulator.lines()).toEqual(["pantalla alternativa"]);
    act(() => r.shell.write("\u001b[?1049l"));
    await r.settle();
    expect(r.emulator.terminal.buffer.active.type).toBe("normal");
    expect(r.emulator.lines()[0]).toBe("RPT");

    act(() => r.shell.write(Array.from({ length: 200 }, (_, i) => `linea ${i}`).join("\r\n")));
    await r.settle();
    expect(r.emulator.terminal.buffer.normal.length).toBeGreaterThan(200);
    expect(r.emulator.lines()).toContain("linea 0");
  });

  it("thousands of output frames reach the emulator in order, nothing lost", async () => {
    const r = await setUp({ buffer: "" });
    act(() => {
      for (let i = 0; i < 3_000; i++) r.shell.write(`frame ${i}\r\n`);
    });
    await r.settle();
    await r.settle();
    const lines = r.emulator.lines();
    expect(lines).toHaveLength(3_000);
    expect(lines.every((line, i) => line === `frame ${i}`)).toBe(true);
    // About 3.5 s alone (3,000 frames through xterm's headless parser): Vitest's 5 s default is too close when the
    // whole suite runs in parallel.
  }, 30_000);

  it("each key is a terminal.in in order and Ctrl+C is \\u0003", async () => {
    const r = await setUp();
    for (const key of "ls -la") r.emulator.press(key);
    r.emulator.press("Enter");
    r.emulator.press("c", { ctrlKey: true });
    await r.settle();
    expect(r.sentIn().map((data) => decoder.decode(data))).toEqual([..."ls -la", "\r", "\u0003"]);
    expect(typed(r.shell)).toBe("ls -la\r\u0003");
    // This view drives already: typing sends no terminal.drive.
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
  });

  it("a paste of 100 KiB goes in pieces of 16 KiB at most, in order and whole", async () => {
    const r = await setUp();
    const text = Array.from({ length: 100 * 1024 }, (_, i) => String.fromCharCode(97 + (i % 26))).join("");
    r.system.clipboard = text;
    expect(r.emulator.press("V", { ctrlKey: true, shiftKey: true })).toBe(false);
    await r.settle();
    const pieces = r.sentIn();
    expect(pieces.length).toBe(Math.ceil((100 * 1024) / MAX_INPUT_CHUNK_BYTES));
    expect(pieces.every((piece) => piece.length <= MAX_INPUT_CHUNK_BYTES)).toBe(true);
    expect(pieces.map((piece) => decoder.decode(piece)).join("")).toBe(text);
    expect(typed(r.shell)).toBe(text);
  });

  it("a paste is bracketed when the program asked for it", async () => {
    const r = await setUp();
    act(() => r.shell.write("\u001b[?2004h"));
    await r.settle();
    r.system.clipboard = "uno\ndos";
    r.emulator.press("V", { ctrlKey: true, shiftKey: true });
    await r.settle();
    expect(typed(r.shell)).toBe("\u001b[200~uno\rdos\u001b[201~");
  });

  describe("an image on this computer's clipboard", () => {
    const AGENT = { terminalKey: { sessionId: SHARED, slot: "agent" } };
    const PASTE = { ctrlKey: true, shiftKey: true };
    const shown = (r: Rig) => noticesOf(r.built.app.client).state.value.map((n) => (n.content.kind === "app" ? n.content.text : ""));

    /** A view of the agent's terminal (or `slot`'s) on another computer, with a picture on this one's clipboard. */
    async function remoteTerminal(slot = "agent") {
      vi.stubGlobal("createImageBitmap", async () => ({ width: 10, height: 10, close() {} }));
      vi.stubGlobal("OffscreenCanvas", class {
        getContext() {
          return { fillRect() {}, drawImage() {} };
        }
        async convertToBlob() {
          return { type: "image/jpeg", size: 3, arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer };
        }
      });
      const r = await setUp({ engineId: REMOTE, props: { terminalKey: { sessionId: SHARED, slot } }, beforeRemote: (remote) => void remote.open(SHARED, "agent", "> ") });
      r.system.pictures = [new File([new Uint8Array([9])], "clipboard", { type: "image/png" })];
      return { r, terminal: r.remote.terminal(SHARED, slot)! };
    }

    /** Loses the connection when called, and the paste in flight fails with it, as on a real one. */
    function losable(r: Rig): () => void {
      const session = r.built.engines.remote.link.current;
      const call = session.call.bind(session);
      session.call = (method, params) => {
        if (method !== RpcMethods.TerminalPasteImages.name) return call(method, params);
        const lost = new Promise<never>((_, reject) => {
          session.state.subscribe((state) => {
            if (state.kind === "closed") reject(CallError.disconnected(method, null));
          });
        });
        return Promise.race([call(method, params), lost]);
      };
      return () => r.built.engines.remote.link.drop();
    }

    it.each([["Ctrl+Shift+V", "agent", PASTE], ["Ctrl+V", "agent", { ctrlKey: true }], ["Ctrl+Shift+V", "shell", PASTE]])("%s in the %s's terminal of another computer sends it to its engine, and what is typed meanwhile goes after it", async (_, slot, modifiers) => {
      const { r, terminal } = await remoteTerminal(slot);
      const gate = new Gate();
      r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, gate);
      expect(r.emulator.press("v", modifiers)).toBe(false);
      r.emulator.typeText(" mira\r");
      await r.settle();
      expect(r.container.querySelector(".koe-terminal-pasting")?.textContent).toBe(es("terminal_images_pasting"));
      expect(typed(terminal)).toBe("");
      gate.open();
      await r.settle();
      expect(typed(terminal)).toBe("<image> mira\r");
      expect(r.container.querySelector(".koe-terminal-pasting")).toBeNull();
      expect(r.built.engines.remote.host.callsOf(RpcMethods.TerminalPasteImages)[0]?.paramsOf(RpcMethods.TerminalPasteImages)).toEqual({
        sessionId: SHARED, slot, images: [{ mimeType: "image/jpeg", data: new Uint8Array([1, 2, 3]) }],
      });
      expect(shown(r)).toEqual([]);
    });

    it.each([["unknown_method", "engine_remedy_update_engine"], ["internal", "session_action_failed"]] as const)("refused with %s, it says so and drops what was typed meanwhile", async (code, text) => {
      const { r, terminal } = await remoteTerminal();
      r.built.engines.remote.host.failing.set(RpcMethods.TerminalPasteImages.name, code);
      r.emulator.press("v", PASTE);
      r.emulator.typeText("mira\r");
      await r.settle();
      expect(shown(r)).toEqual([es(text)]);
      expect(typed(terminal)).toBe("");
      r.emulator.typeText("otra");
      await r.settle();
      expect(typed(terminal)).toBe("otra");
    });

    it("without one, text pastes as ever and Ctrl+V is the agent's key, in order with the keys after it", async () => {
      const { r, terminal } = await remoteTerminal();
      r.system.pictures = [];
      r.system.clipboard = "texto";
      r.emulator.press("v", PASTE);
      r.emulator.typeText("1");
      await r.settle();
      r.emulator.press("v", { ctrlKey: true });
      r.emulator.typeText("2");
      await r.settle();
      expect(typed(terminal)).toBe("texto1\u00162");
      expect(r.callsOf(RpcMethods.TerminalPasteImages, "remote")).toBe(0);
    });

    it("a text pasted while an image is on its way goes after it, before what is typed next", async () => {
      const { r, terminal } = await remoteTerminal();
      const gate = new Gate();
      r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, gate);
      r.emulator.press("v", PASTE);
      await r.settle();
      r.system.pictures = [];
      r.system.clipboard = "texto";
      r.emulator.press("v", PASTE);
      // Read when it was pasted, not when its turn comes.
      await r.settle();
      r.system.clipboard = "otro";
      r.emulator.typeText("!");
      gate.open();
      await r.settle();
      expect(typed(terminal)).toBe("<image>texto!");
    });

    it("two texts pasted in a row both go, in order", async () => {
      const { r, terminal } = await remoteTerminal();
      r.system.pictures = [];
      r.system.clipboard = "uno";
      r.emulator.press("v", PASTE);
      r.emulator.press("v", PASTE);
      r.emulator.typeText("!");
      await r.settle();
      expect(typed(terminal)).toBe("unouno!");
    });

    it("an image pasted while another is on its way goes after it, each with what was typed behind it", async () => {
      const { r, terminal } = await remoteTerminal();
      const gate = new Gate();
      r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, gate);
      r.emulator.press("v", PASTE);
      r.emulator.typeText(" y ");
      r.emulator.press("v", { ctrlKey: true });
      r.emulator.typeText("\r");
      await r.settle();
      expect(r.callsOf(RpcMethods.TerminalPasteImages, "remote")).toBe(1);
      gate.open();
      await r.settle();
      expect(typed(terminal)).toBe("<image> y <image>\r");
      expect(r.container.querySelector(".koe-terminal-pasting")).toBeNull();
    });

    it("an image that fails drops all that was pasted and typed behind it, and says so once", async () => {
      const { r, terminal } = await remoteTerminal();
      r.built.engines.remote.host.failing.set(RpcMethods.TerminalPasteImages.name, "internal");
      r.emulator.press("v", PASTE);
      r.emulator.typeText("mira");
      r.emulator.press("v", PASTE);
      r.emulator.typeText("\r");
      await r.settle();
      expect(r.callsOf(RpcMethods.TerminalPasteImages, "remote")).toBe(1);
      expect(shown(r)).toEqual([es("session_action_failed")]);
      expect(typed(terminal)).toBe("");
    });

    it("an error nobody expected fails as any other: it says so and typing goes on", async () => {
      const { r, terminal } = await remoteTerminal();
      r.built.app.dispatcher.request = () => Promise.reject(new TypeError("broken"));
      r.emulator.press("v", PASTE);
      r.emulator.typeText("mira\r");
      await r.settle();
      expect(shown(r)).toEqual([es("session_action_failed")]);
      expect(r.container.querySelector(".koe-terminal-pasting")).toBeNull();
      r.emulator.typeText("otra");
      await r.settle();
      expect(typed(terminal)).toBe("otra");
    });

    it.each([["shell", {}], ["process", { engineId: REMOTE }]])("a %s that takes none never waits for the clipboard: its keys go while it is read", async (slot, props) => {
      const r = await setUp({ ...props, props: { terminalKey: { sessionId: SHARED, slot } }, beforeRemote: (remote) => void remote.open(SHARED, "process", "> ") });
      const terminal = (slot === "shell" ? r.own : r.remote).terminal(SHARED, slot)!;
      r.system.paste = () => new Promise(() => {});
      r.emulator.press("v", PASTE);
      await r.settle();
      r.emulator.typeText("ls\r");
      await r.settle();
      expect(typed(terminal)).toBe("ls\r");
    });

    it("a text whose view leaves before the clipboard answers still goes, bracketed as asked, before what was typed behind it", async () => {
      const { r, terminal } = await remoteTerminal();
      act(() => terminal.write("\u001b[?2004h"));
      await r.settle();
      r.system.pictures = [];
      let answer = (_: string): void => {};
      r.system.paste = () => new Promise((resolve) => (answer = resolve));
      r.emulator.press("v", PASTE);
      r.emulator.typeText("\r");
      await r.settle();
      cleanup();
      answer("rm\nx");
      await r.settle();
      expect(typed(terminal)).toBe("\u001b[200~rm\rx\u001b[201~\r");
    });

    it("a text that cannot be read drops what was typed behind it", async () => {
      const { r, terminal } = await remoteTerminal();
      r.system.pictures = [];
      r.system.paste = () => Promise.reject(new Error("no clipboard"));
      r.emulator.press("v", PASTE);
      r.emulator.typeText("\r");
      await r.settle();
      expect(typed(terminal)).toBe("");
      r.emulator.typeText("otra");
      await r.settle();
      expect(typed(terminal)).toBe("otra");
    });

    it.each([["with its view", false], ["once its view left", true]])("the terminal opened on another device meanwhile, %s: the images behind it do not go, nor what was typed", async (_, leaves) => {
      const { r, terminal } = await remoteTerminal();
      const gate = new Gate();
      r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, gate);
      r.emulator.press("v", PASTE);
      r.emulator.press("v", PASTE);
      r.emulator.typeText("mira\r");
      await r.settle();
      if (leaves) cleanup();
      await r.settle();
      act(() => terminal.placeOn("ipad"));
      await r.settle();
      act(() => gate.open());
      await r.settle();
      expect(typed(terminal)).toBe("<image>");
      expect(shown(r)).toEqual([]);
    });

    describe("whose view leaves while it is on its way", () => {
      async function left() {
        const { r, terminal } = await remoteTerminal();
        const lose = losable(r);
        const gate = new Gate();
        r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, gate);
        r.emulator.press("v", PASTE);
        r.emulator.typeText(" mira\r");
        await r.settle();
        cleanup();
        await r.settle();
        expect(terminalsOf(r.built.app.client).viewsOf(REMOTE, AGENT.terminalKey)).toBe(0);
        return { r, terminal, gate, lose };
      }

      it("goes on, and what was typed behind it follows", async () => {
        const { r, terminal, gate } = await left();
        gate.open();
        await r.settle();
        expect(typed(terminal)).toBe("<image> mira\r");
      });

      it("a failure is still told, and nothing typed behind it goes", async () => {
        const { r, terminal, lose } = await left();
        lose();
        await r.settle();
        expect(shown(r)).toEqual([es("session_action_failed")]);
        expect(typed(terminal)).not.toContain("mira");
      });

      it("types nothing once the terminal is open on another device", async () => {
        const { r, terminal, gate } = await left();
        act(() => terminal.placeOn("ipad"));
        gate.open();
        await r.settle();
        expect(typed(terminal)).toBe("<image>");
      });
    });

    it("the connection lost while it is on its way: it says so, drops what was typed, and typing works once back", async () => {
      const { r, terminal } = await remoteTerminal();
      const lose = losable(r);
      r.built.engines.remote.host.gates.set(RpcMethods.TerminalPasteImages.name, new Gate());
      r.emulator.press("v", PASTE);
      r.emulator.typeText("mira\r");
      await r.settle();
      act(lose);
      await r.settle();
      expect(shown(r)).toEqual([es("session_action_failed")]);
      expect(r.container.querySelector(".koe-terminal-pasting")).toBeNull();
      act(() => void r.built.engines.remote.link.connect({ transport: "tcp" }));
      await r.settle();
      r.emulator.typeText("otra");
      await r.settle();
      expect(typed(terminal)).toBe("otra");
    });

    it("Ctrl+V is still a key in another computer's shell, and in this computer's agent", async () => {
      const { r, terminal } = await remoteTerminal("shell");
      expect(r.emulator.press("v", { ctrlKey: true })).toBe(true);
      await r.settle();
      expect(typed(terminal)).toBe("\u0016");
      cleanup();

      const own = await setUp({ props: AGENT, beforeOwn: (own) => void own.open(SHARED, "agent", "> ") });
      own.system.pictures = r.system.pictures;
      expect(own.emulator.press("v", { ctrlKey: true })).toBe(true);
      own.emulator.press("v", PASTE);
      await own.settle();
      expect(typed(own.own.terminal(SHARED, "agent")!)).toBe("\u0016");
      expect(own.callsOf(RpcMethods.TerminalPasteImages)).toBe(0);
    });
  });

  it("copies the selection with Ctrl+Shift+C on Linux, and ⌘C/⌘V on macOS", async () => {
    const pc = await setUp();
    pc.emulator.select("lo seleccionado");
    expect(pc.emulator.press("C", { ctrlKey: true, shiftKey: true })).toBe(false);
    await pc.settle();
    expect(pc.system.copied).toEqual(["lo seleccionado"]);
    expect(pc.sentIn()).toEqual([]);
    cleanup();

    const mac = await setUp({ keyboard: "mac" });
    mac.emulator.select("en el Mac");
    mac.system.clipboard = "pegado";
    expect(mac.emulator.press("c", { metaKey: true })).toBe(false);
    expect(mac.emulator.press("v", { metaKey: true })).toBe(false);
    await mac.settle();
    expect(mac.system.copied).toEqual(["en el Mac"]);
    expect(typed(mac.shell)).toBe("pegado");
    // On macOS Ctrl+C is still the interrupt.
    mac.emulator.press("c", { ctrlKey: true });
    await mac.settle();
    expect(typed(mac.shell)).toBe("pegado\u0003");
  });

  it("a link opens with the system's modifier only, as it is: in the browser, or a remote engine's loopback in the session's Web tab", async () => {
    const own = await setUp();
    own.emulator.clickLink("http://localhost:5173/app");
    own.emulator.clickLink("file:///etc/passwd", { ctrlKey: true });
    own.emulator.clickLink("http://localhost:5173/app", { ctrlKey: true });
    await own.settle();
    // The own engine: as it is.
    expect(own.system.opened).toEqual(["http://localhost:5173/app"]);
    cleanup();

    // A remote engine's loopback (any form) goes to the session's Web tab as it is; another host, to the browser.
    const remote = await setUp({ engineId: REMOTE });
    for (const url of ["http://localhost:3000/x", "http://127.0.0.1:8080/x?y=1", "http://[::1]:5173/", "http://0.0.0.0:3000/"]) remote.emulator.clickLink(url, { ctrlKey: true });
    remote.emulator.clickLink("https://example.com/", { ctrlKey: true });
    await remote.settle();
    expect(remote.system.opened).toEqual(["https://example.com/"]);
    expect(remote.webOpened).toEqual([
      `${REMOTE}/${SHARED} http://localhost:3000/x`,
      `${REMOTE}/${SHARED} http://127.0.0.1:8080/x?y=1`,
      `${REMOTE}/${SHARED} http://[::1]:5173/`,
      `${REMOTE}/${SHARED} http://0.0.0.0:3000/`,
    ]);
    cleanup();

    // A process's output has no session of its own: its loopback opens only in the one its dock gives.
    const process = await setUp({ engineId: REMOTE, props: { terminalKey: { sessionId: SHARED, slot: "process" } } });
    process.emulator.clickLink("http://localhost:3000/", { ctrlKey: true });
    await process.settle();
    expect(process.webOpened).toEqual([]);
    expect(process.system.opened).toEqual([]);
    cleanup();

    const mac = await setUp({ keyboard: "mac" });
    mac.emulator.clickLink("http://localhost:3000/", { ctrlKey: true });
    mac.emulator.clickLink("http://localhost:3000/", { metaKey: true });
    await mac.settle();
    expect(mac.system.opened).toEqual(["http://localhost:3000/"]);
  });

  it("open on another device: «Abierta en ‹dispositivo›» and «Abrir aquí» instead of the terminal; a relayout takes nothing", async () => {
    const r = await setUp();
    const ipad = new OtherDevice("ipad");
    act(() => void r.shell.subscribeNow(ipad, 60, 20, true));
    await r.settle();
    expect(notices(r)).toEqual([es("terminal_open_on", "iPad de Ana") + es("terminal_one_device_at_a_time") + es("terminal_open_here")]);
    expect(one(r.container, ".koe-terminal-elsewhere-title").textContent).toBe("Abierta en iPad de Ana");
    expect(r.emulator.inputEnabled).toBe(false);

    // A second of relayouts (a window being resized), and clicks on what was the terminal: nothing taken from the iPad.
    for (let i = 0; i < 60; i++) {
      await r.relayout({ cols: 100 + i, rows: 30 });
      await r.wait(16);
    }
    await r.wait(RESIZE_SETTLE_MS);
    fireEvent.mouseDown(viewport(r));
    await r.settle();
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ driverClientId: "ipad", openOnClientId: "ipad", cols: 60, rows: 20 });

    // «Abrir aquí»: one terminal.drive with the view's size now, a second press sends nothing.
    fireEvent.click(one(r.container, "[data-action='open-here']"));
    fireEvent.click(one(r.container, "[data-action='open-here']"));
    await r.settle();
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(1);
    expect(r.built.engines.own.host.callsOf(RpcMethods.TerminalDrive)[0]?.paramsOf(RpcMethods.TerminalDrive)).toEqual({ sessionId: SHARED, slot: "shell", cols: 159, rows: 30 });
    expect(r.shell.snapshot()).toMatchObject({ driverClientId: `c-${OWN_ENGINE_ID}`, openOnClientId: `c-${OWN_ENGINE_ID}`, cols: 159, rows: 30 });
    expect(r.emulator.size).toEqual({ cols: 159, rows: 30 });
    expect(notices(r)).toEqual([]);
    expect(r.emulator.inputEnabled).toBe(true);

    // The iPad opens it again: the notice comes back, and nobody takes it in answer.
    act(() => void r.shell.drive(ipad, 60, 20));
    await r.settle();
    expect(one(r.container, ".koe-terminal-elsewhere-title").textContent).toBe("Abierta en iPad de Ana");
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(1);
  });

  it("a view whose session says whether it is on screen (the agent's) shows no notice open on another device, and types nothing", async () => {
    const r = await setUp({ props: { ownedBySession: true } });
    act(() => void r.shell.subscribeNow(new OtherDevice("ipad"), 60, 20, true));
    await r.settle();
    expect(notices(r)).toEqual([]);
    expect(r.emulator.inputEnabled).toBe(false);
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
  });

  it("a view opened with the user's take subscribes with drive and takes the terminal from another device", async () => {
    const r = await setUp({ props: { take: true }, before: (shell) => void shell.subscribeNow(new OtherDevice("ipad"), 60, 20, true) });
    const subscribes = r.built.engines.own.host.callsOf(RpcMethods.TerminalSubscribe).map((call) => call.paramsOf(RpcMethods.TerminalSubscribe));
    expect(subscribes).toEqual([{ sessionId: SHARED, slot: "shell", cols: 100, rows: 30, drive: true }]);
    expect(r.shell.snapshot()).toMatchObject({ driverClientId: `c-${OWN_ENGINE_ID}`, openOnClientId: `c-${OWN_ENGINE_ID}` });
    expect(notices(r)).toEqual([]);
  });

  it("a key while it is open on another device is not typed and takes nothing", async () => {
    const r = await setUp();
    act(() => void r.shell.subscribeNow(new OtherDevice("iphone"), 60, 20, true));
    await r.settle();
    r.emulator.press("x");
    await r.settle();
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ driverClientId: "iphone", typed: "" });
  });

  it("a continuous relayout while driving is one terminal.resize once it stops", async () => {
    const r = await setUp();
    for (let i = 0; i < 60; i++) {
      await r.relayout({ cols: 100 + i, rows: 30 + (i % 3) });
      await r.wait(16);
    }
    expect(r.callsOf(RpcMethods.TerminalResize)).toBe(0);
    await r.wait(RESIZE_SETTLE_MS);
    expect(r.callsOf(RpcMethods.TerminalResize)).toBeLessThanOrEqual(2);
    expect(r.callsOf(RpcMethods.TerminalResize)).toBe(1);
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ cols: 159, rows: 32 });
    expect(r.emulator.size).toEqual({ cols: 159, rows: 32 });
  });

  it("when the device where it is open closes its view, it stays open there and nothing is taken", async () => {
    const r = await setUp();
    const iphone = new OtherDevice("iphone");
    act(() => void r.shell.subscribeNow(iphone, 60, 20, true));
    await r.settle();
    expect(notices(r)).toHaveLength(1);
    act(() => r.shell.unsubscribe(iphone));
    await r.settle();
    // Taking it whenever another device let it go made the size bounce between them.
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ cols: 60, rows: 20 });
    expect(notices(r)).toHaveLength(1);
  });

  it("never sends a size of 0: a hidden view waits for a size, and hiding it sends nothing", async () => {
    const r = await setUp({ fits: undefined });
    expect(r.callsOf(RpcMethods.TerminalSubscribe)).toBe(0);
    expect(phase(r)).toBe("waiting");
    expect(one(r.container, "[data-loading]").textContent).toBe(es("loading_terminal"));

    await r.relayout({ cols: 90, rows: 25 });
    await r.wait(RESIZE_SETTLE_MS);
    expect(r.built.engines.own.host.callsOf(RpcMethods.TerminalSubscribe).map((call) => call.paramsOf(RpcMethods.TerminalSubscribe))).toEqual([
      { sessionId: SHARED, slot: "shell", cols: 90, rows: 25, resume: true },
    ]);

    await r.relayout(undefined);
    await r.wait(RESIZE_SETTLE_MS);
    expect(r.callsOf(RpcMethods.TerminalResize)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ cols: 90, rows: 25 });
  });

  it("a conflict answering a resize is no error", async () => {
    const r = await setUp();
    r.built.engines.own.host.failing.set(RpcMethods.TerminalResize.name, "conflict");
    await r.relayout({ cols: 110, rows: 30 });
    await r.wait(RESIZE_SETTLE_MS);
    expect(r.callsOf(RpcMethods.TerminalResize)).toBe(1);
    expect(phase(r)).toBe("live");
    expect(r.failed).toEqual([]);
    expect(r.container.querySelector("[data-failed]")).toBeNull();
  });

  it("an engine that drops keeps the last screen without resizing and types nothing; back, it subscribes without drive, gets the terminal back and repaints without duplicating", async () => {
    // Opened with the user's take: open here.
    const r = await setUp({ buffer: "uno\r\n", props: { take: true } });
    act(() => r.shell.write("dos\r\n"));
    await r.settle();
    expect(r.emulator.lines()).toEqual(["uno", "dos"]);

    act(() => r.built.engines.own.link.drop());
    await r.settle();
    expect(notices(r)).toEqual([]);
    expect(r.emulator.lines()).toEqual(["uno", "dos"]);
    r.emulator.press("x");
    r.system.clipboard = "pegado";
    r.emulator.press("V", { ctrlKey: true, shiftKey: true });
    fireEvent.mouseDown(viewport(r));
    await r.settle();
    expect(typed(r.shell)).toBe("");

    act(() => r.shell.write("tres\r\n"));
    act(() => void r.built.engines.own.link.connect());
    await r.settle();
    const subscribes = r.built.engines.own.host.callsOf(RpcMethods.TerminalSubscribe).map((call) => call.paramsOf(RpcMethods.TerminalSubscribe));
    expect(subscribes).toHaveLength(2);
    expect(subscribes[1]).toEqual({ sessionId: SHARED, slot: "shell", cols: 100, rows: 30, resume: true });
    // Open here, the engine gave it back: nothing was taken.
    expect(r.callsOf(RpcMethods.TerminalDrive)).toBe(0);
    expect(r.shell.snapshot()).toMatchObject({ openOnClientId: `c-${OWN_ENGINE_ID}` });
    expect(r.emulator.resets).toBe(1);
    expect(r.emulator.lines()).toEqual(["uno", "dos", "tres"]);
    expect(notices(r)).toEqual([]);
    expect(phase(r)).toBe("live");
    // Nothing typed offline was kept to be sent now.
    expect(typed(r.shell)).toBe("");
  });

  it("terminal.closed leaves the last screen, types nothing and tells the tab", async () => {
    const r = await setUp({ buffer: "adiós\r\n" });
    act(() => r.shell.end());
    await r.settle();
    expect(phase(r)).toBe("closed");
    expect(r.closed).toEqual(["exited"]);
    expect(r.emulator.lines()).toEqual(["adiós"]);
    expect(r.emulator.inputEnabled).toBe(false);
  });

  it("a refused terminal.subscribe says the terminal could not be opened and tells the tab", async () => {
    const r = await setUp({ refuse: "unavailable" });
    expect(phase(r)).toBe("failed");
    expect(r.failed).toEqual(["unavailable"]);
    expect(one(r.container, "[data-failed]").textContent).toBe(es("terminal_failed"));
    expect(r.container.querySelector("[data-loading]")).toBeNull();
  });

  it("the same session id in two engines: each view types into its own engine's terminal", async () => {
    const r = await setUp({ engineId: REMOTE });
    r.emulator.press("r");
    await r.settle();
    expect(typed(r.remote.terminal(SHARED, "shell")!)).toBe("r");
    expect(typed(r.shell)).toBe("");
    expect(r.emulator.lines()).toEqual(["remote$ r"]);
    expect(r.callsOf(RpcMethods.TerminalSubscribe, "own")).toBe(0);
  });

  it("leaving the view unsubscribes the terminal", async () => {
    const r = await setUp();
    expect(r.shell.subscribers()).toEqual([`c-${OWN_ENGINE_ID}`]);
    cleanup();
    await act(async () => settle());
    expect(r.callsOf(RpcMethods.TerminalUnsubscribe)).toBe(1);
    expect(r.shell.subscribers()).toEqual([]);
    expect(r.emulator.disposed).toBe(true);
  });
});
