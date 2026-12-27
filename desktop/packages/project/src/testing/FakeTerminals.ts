/*
 * The fake engine's `terminal.*` (Android's `testing/engine/FakeTerminals.kt`), for the tests only: nothing here
 * ships in the app. One `FakeTerminals` holds the fake PTYs and answers `terminal.subscribe`, `unsubscribe`,
 * `resize`, `drive`, `close`, `release`, `paste_images`, `session.open_view` and `terminal.in` as the engine does. It
 * serves both test doubles: the fake engine that speaks KoeWire (`terminalDomain(terminals)` → `new FakeEngine({ domains })`) and the fake host of the window's tests
 * (`installTerminals(host, terminals)`).
 */
import type { ProtocolSession } from "@koe/koewire-client";
import { type FakeConnection, type FakeDomain, type FakeEngine, type FakeHost, FakeRpcError, FakeSession, type RpcFields, readParams, resultFields } from "@koe/testing";
import { type Message, RpcMethods, type Session } from "@koecode/koewire";
import { FakeTerminal, type TerminalViewer, deviceOf } from "./FakeTerminal";

/** The device a session's agent terminal is open on now (`Session.agent_terminal_open_on`; undefined: none). */
export type AgentOpenOnListener = (sessionId: string, terminalDevice: string | undefined) => void;

const AGENT = "agent";

const SHELL = "shell";

/** Finds the terminal `sessionId` names in a slot for `viewer`, or throws a {@link FakeRpcError}. */
export type TerminalFinder = (viewer: TerminalViewer, sessionId: string) => FakeTerminal;

/**
 * The fake PTYs of an engine, by slot. A slot is served by a {@link TerminalFinder} ({@link serve}: the processes'
 * `process`) or by the terminals {@link add}ed to it (a session's `agent` and `shell`). A slot nobody serves, or a
 * terminal its backend does not find, is `not_found`; driving a terminal one is not subscribed to is `conflict`.
 * As on the engine (`Manager.Shell`), subscribing to a session's `shell` starts one when none runs (never opened,
 * exited or closed), with an empty screen; `terminal.close` of a `shell` drops the caller's subscription and ends
 * it (the other viewers get `terminal.closed`), and of any other slot only drops the subscription.
 *
 * Difference with Android: what follows the answer to `terminal.subscribe` (the output written meanwhile,
 * `terminal.driver`) goes right before the answer, not after it. The app's registry applies a terminal's frames in
 * its store's queue only once its `terminal.subscribe` is done, so the order it paints is the same.
 */
export class FakeTerminals {
  private readonly finders = new Map<string, TerminalFinder>();
  private readonly added = new Map<string, FakeTerminal>();
  /** The device each session's agent terminal is open on, as last told (it outlives the terminal). */
  private readonly agentOpenOn = new Map<string, string>();
  /** The view each device's user last chose for each session (Chat: `release`; Terminal: `drive`), by `device/session`. */
  private readonly chosen = new Map<string, "chat" | "terminal">();
  /** Told whenever a session's agent terminal changes device: the engine's `Session.agent_terminal_open_on`. */
  readonly agentListeners = new Set<AgentOpenOnListener>();

  /** Serves `slot` with `find` (replacing the terminals added to it). */
  serve(slot: string, find: TerminalFinder): void {
    this.finders.set(slot, find);
  }

  /** A terminal of a session's slot (`agent`, `shell`): the engine finds it by `session_id`. */
  add(terminal: FakeTerminal): FakeTerminal {
    this.added.set(keyOf(terminal.sessionId, terminal.slot), terminal);
    if (terminal.slot === AGENT) {
      const sessionId = terminal.sessionId;
      // A session's agent terminal that starts again is open where it was.
      const openOn = this.agentOpenOn.get(sessionId);
      if (openOn !== undefined && terminal.openOnDevice === undefined) terminal.placeOn(openOn);
      terminal.onOwnerChanged = (device) => this.agentMoved(sessionId, device);
    }
    return terminal;
  }

  /** Where `sessionId`'s agent terminal is open now, if anywhere. */
  agentTerminalOpenOn(sessionId: string): string | undefined {
    return this.agentOpenOn.get(sessionId);
  }

  /** Adds a new {@link FakeTerminal} with `initial` on its screen. */
  open(sessionId: string, slot: string, initial: Uint8Array | string = ""): FakeTerminal {
    return this.add(new FakeTerminal(sessionId, slot, initial));
  }

  /** The terminal added for `sessionId`'s `slot`. */
  terminal(sessionId: string, slot: string): FakeTerminal | undefined {
    return this.added.get(keyOf(sessionId, slot));
  }

  /** Forgets the terminal of `sessionId`'s `slot` (a closed shell): a new subscription finds none. */
  remove(sessionId: string, slot: string): void {
    this.added.delete(keyOf(sessionId, slot));
  }

  // --- The calls, as the engine answers them -----------------------------------------------------

  subscribe(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalSubscribe, params);
    const terminal = p.slot === SHELL && !this.finders.has(SHELL) ? this.shell(p.sessionId) : this.find(viewer, p.sessionId, p.slot);
    const [result, then] = terminal.subscribe(viewer, p.cols, p.rows, p.drive === true, p.resume === true);
    if (p.drive === true) this.chosen.set(`${deviceOf(viewer)}/${p.sessionId}`, "terminal");
    then();
    return resultFields(RpcMethods.TerminalSubscribe, result);
  }

  unsubscribe(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalUnsubscribe, params);
    this.find(viewer, p.sessionId, p.slot).unsubscribe(viewer);
    return resultFields(RpcMethods.TerminalUnsubscribe, {});
  }

  resize(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalResize, params);
    this.find(viewer, p.sessionId, p.slot).resize(viewer, p.cols, p.rows);
    return resultFields(RpcMethods.TerminalResize, {});
  }

  drive(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalDrive, params);
    if (!this.find(viewer, p.sessionId, p.slot).drive(viewer, p.cols, p.rows)) throw new FakeRpcError("conflict", `not subscribed to terminal ${p.slot}`);
    this.chosen.set(`${deviceOf(viewer)}/${p.sessionId}`, "terminal");
    return resultFields(RpcMethods.TerminalDrive, {});
  }

  /**
   * `terminal.release`: open on the caller's device, the terminal is open on none now (a session's agent terminal
   * also when it is not running); one open on another device stays.
   */
  release(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalRelease, params);
    this.chosen.set(`${deviceOf(viewer)}/${p.sessionId}`, "chat");
    this.releaseOnDevice(viewer, p.sessionId, p.slot);
    return resultFields(RpcMethods.TerminalRelease, {});
  }

  private releaseOnDevice(viewer: TerminalViewer, sessionId: string, slot: string): void {
    const terminal = this.terminalOf(sessionId, slot);
    if (terminal !== undefined) terminal.release(viewer);
    else if (slot === AGENT && this.agentOpenOn.get(sessionId) === deviceOf(viewer)) this.agentMoved(sessionId, undefined);
  }

  /**
   * `session.open_view`: the session became the one on the caller's screen. The view it shows it in is the one its user
   * last chose for it there (Chat, Terminal), or else `view`: with the terminal, the
   * agent's terminal is the caller's device's now, from whichever device had it.
   */
  openView(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.SessionOpenView, params);
    const device = deviceOf(viewer);
    const view = this.chosen.get(`${device}/${p.sessionId}`) ?? p.view;
    if (view === "chat") this.releaseOnDevice(viewer, p.sessionId, AGENT);
    if (view === "terminal" && this.agentOpenOn.get(p.sessionId) !== device) {
      const terminal = this.terminalOf(p.sessionId, AGENT);
      if (terminal !== undefined) terminal.placeOn(device, viewer.device);
      else this.agentMoved(p.sessionId, device);
    }
    return resultFields(RpcMethods.SessionOpenView, { view: this.agentOpenOn.get(p.sessionId) === device ? "terminal" : "chat" });
  }

  /** `terminal.close`: the caller stops following it; a `shell` ends (its other viewers get `terminal.closed`). */
  close(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalClose, params);
    const terminal = this.find(viewer, p.sessionId, p.slot);
    terminal.unsubscribe(viewer);
    if (p.slot === SHELL) terminal.end();
    return resultFields(RpcMethods.TerminalClose, {});
  }

  /** `terminal.paste_images`: the engine types each image's path; here, `<image>` per image. */
  pasteImages(viewer: TerminalViewer, params: RpcFields | undefined): RpcFields {
    const p = readParams(RpcMethods.TerminalPasteImages, params);
    this.find(viewer, p.sessionId, p.slot).type(viewer, new TextEncoder().encode("<image>".repeat(p.images.length)));
    return resultFields(RpcMethods.TerminalPasteImages, {});
  }

  /** The session's shell that runs, or a new one (the engine starts it in the session's folder). */
  private shell(sessionId: string): FakeTerminal {
    const running = this.added.get(keyOf(sessionId, SHELL));
    return running !== undefined && !running.ended ? running : this.open(sessionId, SHELL);
  }

  /** `terminal.in`: to the terminal it names; a terminal that is gone takes nothing, as on the engine. */
  heard(viewer: TerminalViewer, message: Message): void {
    if (message.type !== "terminal.in") return;
    let terminal: FakeTerminal;
    try {
      terminal = this.find(viewer, message.sessionId, message.slot);
    } catch (e) {
      if (e instanceof FakeRpcError) return;
      throw e;
    }
    terminal.type(viewer, message.data);
  }

  private agentMoved(sessionId: string, device: string | undefined): void {
    if (this.agentOpenOn.get(sessionId) === device) return;
    if (device === undefined) this.agentOpenOn.delete(sessionId);
    else this.agentOpenOn.set(sessionId, device);
    for (const listener of [...this.agentListeners]) listener(sessionId, device);
  }

  /** The terminal added for `sessionId`'s `slot`, without asking a finder. */
  private terminalOf(sessionId: string, slot: string): FakeTerminal | undefined {
    return this.finders.has(slot) ? undefined : this.added.get(keyOf(sessionId, slot));
  }

  private find(viewer: TerminalViewer, sessionId: string, slot: string): FakeTerminal {
    const finder = this.finders.get(slot);
    if (finder !== undefined) return finder(viewer, sessionId);
    const terminal = this.added.get(keyOf(sessionId, slot));
    if (terminal === undefined) throw new FakeRpcError("not_found", `no terminal ${slot} for ${sessionId}`);
    return terminal;
  }
}

/** The `terminal.*` methods of {@link FakeTerminals}, by name, as `call(viewer, params)`. */
function methods(terminals: FakeTerminals): [string, (viewer: TerminalViewer, params: RpcFields | undefined) => RpcFields][] {
  return [
    [RpcMethods.TerminalSubscribe.name, (viewer, params) => terminals.subscribe(viewer, params)],
    [RpcMethods.TerminalUnsubscribe.name, (viewer, params) => terminals.unsubscribe(viewer, params)],
    [RpcMethods.TerminalResize.name, (viewer, params) => terminals.resize(viewer, params)],
    [RpcMethods.TerminalDrive.name, (viewer, params) => terminals.drive(viewer, params)],
    [RpcMethods.TerminalClose.name, (viewer, params) => terminals.close(viewer, params)],
    [RpcMethods.TerminalPasteImages.name, (viewer, params) => terminals.pasteImages(viewer, params)],
    [RpcMethods.TerminalRelease.name, (viewer, params) => terminals.release(viewer, params)],
    [RpcMethods.SessionOpenView.name, (viewer, params) => terminals.openView(viewer, params)],
  ];
}

/**
 * `terminals` as a domain of the fake engine that speaks KoeWire: each connection is a viewer named by its `client_id`,
 * on the device its `hello` describes (`FakeEngine.terminalDeviceOf`). Its sessions say where their agent's terminal is open (`agent_terminal_open_on`).
 */
export function terminalDomain(terminals: FakeTerminals): FakeDomain {
  const viewers = new WeakMap<FakeConnection, TerminalViewer>();
  let engine: FakeEngine | undefined;
  const viewerOf = (connection: FakeConnection): TerminalViewer => {
    let viewer = viewers.get(connection);
    if (viewer === undefined) {
      viewer = {
        clientId: connection.clientId,
        get device() {
          return connection.hello?.client;
        },
        get terminalDevice() {
          return engine?.terminalDeviceOf(connection);
        },
        get isOpen() {
          return connection.isOpen;
        },
        stream: (message) => connection.stream(message),
      };
      viewers.set(connection, viewer);
    }
    return viewer;
  };
  return {
    id: "terminals",
    methods: Object.fromEntries(methods(terminals).map(([name, call]) => [name, (params: RpcFields, ctx: { connection: FakeConnection }) => call(viewerOf(ctx.connection), params)])),
    start(started: FakeEngine) {
      engine = started;
      started.onMessage((connection, message) => terminals.heard(viewerOf(connection), message));
      terminals.agentListeners.add((sessionId, device) => {
        const session = started.state.session(sessionId);
        if (session !== undefined) started.upsertSession({ ...withAgentOpenOn(session, device), rev: session.rev + 1 });
      });
    },
  };
}

/** The device of the fake host's sessions: this desktop. */
export const THIS_DESKTOP = Object.freeze({ kind: "desktop_app", deviceName: "Escritorio", appVersion: "1.0" } as const);

/**
 * `terminals` on the fake host of the window's tests: each session over it is a viewer named by its `client_id`
 * (`c-<engine>`), its stream frames pushed to that session, on this desktop ({@link THIS_DESKTOP},
 * `THIS_DESKTOP_DEVICE`). Its sessions say where their agent's terminal is open (`agent_terminal_open_on`). Returns
 * `terminals`.
 */
export function installTerminals(host: FakeHost, terminals: FakeTerminals): FakeTerminals {
  terminals.agentListeners.add((sessionId, device) => host.updateSession(sessionId, (session) => withAgentOpenOn(session, device)));
  const viewers = new WeakMap<ProtocolSession, TerminalViewer>();
  const viewerOf = (session: ProtocolSession): TerminalViewer => {
    let viewer = viewers.get(session);
    if (viewer === undefined) {
      viewer = {
        clientId: session.host.clientId,
        device: THIS_DESKTOP,
        terminalDevice: session.host.terminalDevice,
        get isOpen() {
          return session.state.value.kind === "open";
        },
        stream: (message) => {
          if (session instanceof FakeSession && session.state.value.kind === "open") session.stream({ message });
        },
      };
      viewers.set(session, viewer);
    }
    return viewer;
  };
  for (const [name, call] of methods(terminals)) {
    host.handlers.set(name, (params, from) => {
      if (from === undefined) throw new FakeRpcError("internal", `${name} without a session`);
      return call(viewerOf(from), params);
    });
  }
  host.listeners.add((frame, from) => terminals.heard(viewerOf(from), frame.message));
  return terminals;
}

/** `session` with its agent's terminal open on `device` (none: undefined). */
function withAgentOpenOn(session: Session, device: string | undefined): Session {
  const copy: { -readonly [K in keyof Session]: Session[K] } = { ...session };
  if (device === undefined) delete copy.agentTerminalOpenOn;
  else copy.agentTerminalOpenOn = device;
  return copy;
}

function keyOf(sessionId: string, slot: string): string {
  return `${sessionId.toLowerCase()}/${slot}`;
}
