/*
 * The project processes of the fake engine (Android's `testing/fake-engine` `FakeProcesses.kt`), for the tests only:
 * nothing here ships in the app. One `FakeProcesses` keeps them in memory and answers `process.list`, `define`,
 * `start`, `stop`, `restart`, `remove` and `output` as the engine does. It serves both test doubles: the fake engine
 * that speaks KoeWire (`new FakeEngine({ domains: [processes.domain()] })`) and the fake host of the window's tests
 * (`installProcesses(host, link, processes)`).
 */
import { GENERATED_ENGINE_TEXTS } from "@koe/shell";
import type { FakeDomain, FakeEngine, FakeHost, FakeLink, FakeMethodHandler, RpcFields } from "@koe/testing";
import { FakeRpcError, FakeSession, KoeWire, fakeMethod, readParams, resultFields } from "@koe/testing";
import {
  KoeValue,
  type Message,
  type ProcessDefineParams,
  type ProjectProcess,
  type ProjectProcessState,
  type RpcMethod,
  RpcMethods,
  type Text,
} from "@koecode/koewire";
import { DEFAULT_TERMINAL_COLS, DEFAULT_TERMINAL_ROWS, FakeTerminal } from "./FakeTerminal";
import type { FakeTerminals } from "./FakeTerminals";

/** The slot of a process's terminal (`session_id` = the process id). */
export const PROCESS_SLOT = "process";

/** `process.output` without `lines`, and its greatest (the engine's `defaultOutputLines`, `maxOutputLines`). */
const DEFAULT_OUTPUT_LINES = 100;
const MAX_OUTPUT_LINES = 1000;

/** A process and the terminal of its last run (undefined while it never ran). */
interface Run {
  process: ProjectProcess;
  terminal: FakeTerminal | undefined;
}

export interface FakeProcessesOptions {
  /** The fake PTYs that serve the processes' terminals (slot `process`); without them a run has a terminal nobody can subscribe to. */
  readonly terminals?: FakeTerminals;
  /** Milliseconds since 1970, for `created_at` and the run dates (`Date.now` otherwise). */
  readonly clock?: () => number;
}

/**
 * The project processes of a fake engine, with the semantics the schema gives
 * `process.list` / `define` / `start` / `stop` / `restart` / `remove` / `output` (protocol/schema/koewire/rpc/process.*.json) and
 * the engine's rules (daemon `internal/domain/processes`):
 *
 * - every change is told as `process.upsert` (the whole process, with a new `rev`) or `process.removed`;
 * - a name is unique in its project regardless of case, and a process id among all projects (`conflict`);
 * - a running process is not started again (`already_running`); stopping writes Ctrl+C into its terminal and it
 *   ends `stopped`; {@link finish} ends a run by itself (`exited` with 0, `failed` otherwise);
 * - a run that cannot be launched ({@link launchFails}) ends `failed` with -1 and answers `unavailable`;
 * - each refusal carries, as `detail`, the engine's reason for a person: a `process_error_*` text of the catalog.
 *
 * Each run has a fake terminal ({@link FakeTerminal}, served by {@link FakeTerminals} with slot `process` and
 * `session_id` = the process id): it writes a few coloured lines when it starts, echoes `terminal.in`, tells
 * `terminal.driver` and, when the run ends, `terminal.closed {exited}` to its subscribers. A new run continues the
 * last one's screen after a dim separator, and whoever subscribes gets the screen so far (`buffer`), also once it
 * ended. A process that never ran has no terminal (`not_found`). `process.output` is that screen as plain text.
 *
 * Differences with Android: the projects are a predicate and a function here ({@link exists}, {@link rootOf}),
 * not a `FakeProjects`; and `process.output`, which Android's double lacks, is added.
 */
export class FakeProcesses {
  /** Whether the engine knows the project (`not_found` otherwise). */
  exists: (projectId: string) => boolean = () => true;
  /** A known project's root folder (`root_directory`); undefined when it has none. */
  rootOf: (projectId: string) => string | undefined = (projectId) => `/fake/projects/${projectId}`;
  /** Whether a run cannot be launched (its folder does not exist, its shell failed). */
  launchFails: (process: ProjectProcess) => boolean = () => false;

  private readonly runs = new Map<string, Run>();
  private readonly clock: () => number;
  private emitter: (message: Message) => void = () => {};
  private lastRev = 0;
  private lastPid = 4_100;
  private ids = 0;

  constructor(options: FakeProcessesOptions = {}) {
    this.clock = options.clock ?? Date.now;
    options.terminals?.serve(PROCESS_SLOT, (_viewer, sessionId) => this.terminalOf(sessionId));
  }

  /** Where the events go: the fake engine's or the fake host's (set by {@link domain} and {@link installProcesses}). */
  emitTo(emit: (message: Message) => void): void {
    this.emitter = emit;
  }

  /** These processes as a domain of the fake engine that speaks KoeWire. */
  domain(): FakeDomain {
    const methods: Record<string, FakeMethodHandler> = {};
    for (const [method, answer] of this.answers()) {
      methods[method.name] = fakeMethod(method, (params) => {
        try {
          return answer(params);
        } catch (e) {
          if (e instanceof FakeRpcError) return e;
          throw e;
        }
      });
    }
    return {
      id: "processes",
      methods,
      start: (engine: FakeEngine) => this.emitTo((message) => engine.emit(message)),
    };
  }

  // --- What the tests ask and do -------------------------------------------------------------------

  /**
   * Gives the engine these processes (no event: the clients load them). One that is not `idle` gets a terminal with
   * its start lines, ended unless it runs.
   */
  seed(seeded: readonly ProjectProcess[]): void {
    for (const process of seeded) {
      this.lastRev = Math.max(this.lastRev, process.rev);
      const run: Run = { process, terminal: undefined };
      if (process.state !== "idle") {
        run.terminal = new FakeTerminal(process.id, PROCESS_SLOT, startLines(process));
        if (!isAlive(run)) run.terminal.end();
      }
      this.runs.set(process.id, run);
    }
  }

  /** The process `processId` now, if there is one. */
  process(processId: string): ProjectProcess | undefined {
    return this.runs.get(processId)?.process;
  }

  /** Every process, by project and then by creation (`process.list` without a project). */
  all(): ProjectProcess[] {
    const byProject = new Map<string, ProjectProcess[]>();
    for (const { process } of this.runs.values()) {
      const list = byProject.get(process.projectId) ?? [];
      list.push(process);
      byProject.set(process.projectId, list);
    }
    return [...byProject.values()].flat();
  }

  /** The terminal of `processId`'s last run, if it ran. */
  terminal(processId: string): FakeTerminal | undefined {
    return this.runs.get(processId)?.terminal;
  }

  /** Everything the terminal of `processId`'s last run showed (the `buffer` a subscriber gets). */
  screen(processId: string): string {
    const screen = this.terminal(processId)?.screen();
    return screen === undefined ? "" : new TextDecoder().decode(screen);
  }

  /** Writes `text` into the running terminal of `processId` (a dev server that prints). */
  print(processId: string, text: string): void {
    this.terminal(processId)?.write(text);
  }

  /** Ends the run of `processId` by itself: `exited` with code 0, `failed` with any other. */
  finish(processId: string, exitCode: number): void {
    const run = this.runs.get(processId);
    if (run === undefined || !isAlive(run)) return;
    this.end(run, exitCode === 0 ? "exited" : "failed", exitCode);
  }

  /** A change by another client: `process` replaced (or added at the end) with a new `rev`, and its event. */
  upsert(process: ProjectProcess): ProjectProcess {
    const run = this.runs.get(process.id) ?? { process, terminal: undefined };
    this.runs.set(process.id, run);
    return this.publish(run, process);
  }

  /** A removal by another client, with its event. */
  remove(processId: string): void {
    const run = this.runs.get(processId);
    if (run === undefined) return;
    this.stop(run);
    this.runs.delete(processId);
    this.emitter({ type: "process.removed", projectId: run.process.projectId, processId });
  }

  // --- The calls, as the engine answers them -----------------------------------------------------

  /** Each method with its answer from typed params (a refusal is thrown as a {@link FakeRpcError}). */
  answers(): [RpcMethod<any, any>, (params: any) => unknown][] {
    const M = RpcMethods;
    return [
      [M.ProcessList, (p: { projectId?: string }) => ({ processes: p.projectId === undefined ? this.all() : this.all().filter((process) => process.projectId === this.known(p.projectId!)) })],
      [M.ProcessDefine, (p: ProcessDefineParams) => this.define(p)],
      [
        M.ProcessStart,
        (p: { projectId: string; processId: string }) => {
          const run = this.find(p.projectId, p.processId);
          if (isAlive(run)) return { process: run.process, alreadyRunning: true };
          return { process: this.start(run) };
        },
      ],
      [M.ProcessStop, (p: { projectId: string; processId: string }) => ({ process: this.stop(this.find(p.projectId, p.processId)) })],
      [
        M.ProcessRestart,
        (p: { projectId: string; processId: string }) => {
          const run = this.find(p.projectId, p.processId);
          this.stop(run);
          return { process: this.start(run) };
        },
      ],
      [
        M.ProcessRemove,
        (p: { projectId: string; processId: string }) => {
          this.remove(this.find(p.projectId, p.processId).process.id);
          return {};
        },
      ],
      [
        M.ProcessOutput,
        (p: { projectId: string; processId: string; lines?: number }) => {
          const run = this.find(p.projectId, p.processId);
          const count = p.lines === undefined ? DEFAULT_OUTPUT_LINES : Math.min(Math.max(p.lines, 1), MAX_OUTPUT_LINES);
          return { lines: plainLines(this.screen(run.process.id)).slice(-count), process: run.process };
        },
      ],
    ];
  }

  private define(p: ProcessDefineParams): { process: ProjectProcess; created: boolean } {
    const projectId = this.known(p.projectId);
    const name = p.name.trim();
    if (name === "") throw refusal("invalid_params", "empty name", "process_error_name_required");
    const command = p.command.trim();
    if (command === "") throw refusal("invalid_params", "empty command", "process_error_command_required");
    const id = p.processId?.trim().toLowerCase();
    let existing: Run | undefined;
    if (id !== undefined && id !== "") {
      existing = this.runs.get(id);
      if (existing !== undefined && existing.process.projectId !== projectId) throw refusal("conflict", `process ${id} belongs to another project`, "process_error_id_taken");
    } else {
      existing = [...this.runs.values()].find((run) => run.process.projectId === projectId && sameName(run.process.name, name));
    }
    const taken = [...this.runs.values()].some((run) => run !== existing && run.process.projectId === projectId && sameName(run.process.name, name));
    if (taken) throw refusal("conflict", `another process of the project is called ${name}`, "process_error_name_taken", { name });
    const folder = blankless(p.folder);
    const url = blankless(p.url);
    const base: ProjectProcess = existing?.process ?? {
      id: id !== undefined && id !== "" ? id : this.nextId(),
      projectId,
      rev: 0,
      name,
      command,
      createdAt: this.clock(),
      state: "idle",
    };
    const { folder: _folder, url: _url, ...rest } = base;
    const process: ProjectProcess = { ...rest, name, command, ...(folder === undefined ? {} : { folder }), ...(url === undefined ? {} : { url }) };
    const run = existing ?? { process, terminal: undefined };
    if (existing === undefined) this.runs.set(process.id, run);
    return { process: this.publish(run, process), created: existing === undefined };
  }

  // --- Runs ------------------------------------------------------------------------------------------

  private known(projectId: string): string {
    if (!this.exists(projectId)) throw refusal("not_found", `no project ${projectId}`, "project_not_found", { project: projectId });
    return projectId;
  }

  private find(projectId: string, processId: string): Run {
    this.known(projectId);
    const run = this.runs.get(processId);
    if (run === undefined || run.process.projectId !== projectId) throw refusal("not_found", `no process ${processId}`, "process_error_not_found");
    return run;
  }

  /** `process` with a new `rev`, kept in `run` and told as `process.upsert`. */
  private publish(run: Run, process: ProjectProcess): ProjectProcess {
    run.process = { ...process, rev: ++this.lastRev };
    this.emitter({ type: "process.upsert", process: run.process });
    return run.process;
  }

  private start(run: Run): ProjectProcess {
    const process = run.process;
    const folder = process.folder;
    const root = this.rootOf(process.projectId);
    const relative = folder === undefined || !(folder.startsWith("/") || folder.startsWith("~"));
    if (relative && root === undefined) throw refusal("invalid_params", "the project has no root folder", "process_error_no_root");
    const directory = relative ? [root, folder].filter((part) => part !== undefined).join("/") : folder!;
    const now = this.clock();
    if (this.launchFails(process)) {
      this.publish(run, { ...withoutRun(process), state: "failed", exitCode: -1, startedAt: now, endedAt: now, workingDirectory: directory });
      throw refusal("unavailable", `could not launch ${process.command}`, "process_error_launch", { command: process.command });
    }
    const previous = run.terminal;
    const screen = previous === undefined ? new Uint8Array() : concat(previous.screen(), new TextEncoder().encode(separator(now)));
    run.terminal = new FakeTerminal(process.id, PROCESS_SLOT, screen, previous?.cols ?? DEFAULT_TERMINAL_COLS, previous?.rows ?? DEFAULT_TERMINAL_ROWS);
    const started = this.publish(run, { ...withoutRun(process), state: "running", pid: ++this.lastPid, startedAt: now, workingDirectory: directory });
    run.terminal.write(startLines(started));
    return started;
  }

  /** Stops `run` if it runs (`stopping`, Ctrl+C in its terminal, then `stopped`); its process as it is then. */
  private stop(run: Run): ProjectProcess {
    if (!isAlive(run)) return run.process;
    this.publish(run, { ...run.process, state: "stopping" });
    run.terminal?.write("^C\r\n");
    return this.end(run, "stopped", undefined);
  }

  private end(run: Run, state: ProjectProcessState, exitCode: number | undefined): ProjectProcess {
    const { pid: _pid, exitCode: _code, ...rest } = run.process;
    const ended = this.publish(run, { ...rest, state, ...(exitCode === undefined ? {} : { exitCode }), endedAt: this.clock() });
    run.terminal?.end();
    return ended;
  }

  /** The terminal of the process `sessionId`: `not_found` unless it is a process's that ran. */
  private terminalOf(sessionId: string): FakeTerminal {
    const terminal = this.runs.get(sessionId.toLowerCase())?.terminal;
    if (terminal === undefined) throw new FakeRpcError("not_found", `process ${sessionId} has not run`);
    return terminal;
  }

  private nextId(): string {
    this.ids++;
    return `9c0e0000-0000-4000-8000-${this.ids.toString(16).padStart(12, "0")}`;
  }
}

/**
 * `processes` on the fake host of the window's tests: its methods answer through the host's handlers, and its events
 * reach the app through `link`'s session, with the host's next `seq`. Returns `processes`.
 */
export function installProcesses(host: FakeHost, link: FakeLink, processes: FakeProcesses): FakeProcesses {
  for (const [method, answer] of processes.answers()) {
    host.handlers.set(method.name, (params: RpcFields | undefined) => resultFields(method, answer(readParams(method, params))));
  }
  processes.emitTo((message) => {
    const session = link.session.value;
    host.seq += 1;
    if (session instanceof FakeSession) session.emit(KoeWire.event(message, host.seq));
  });
  return processes;
}

/** What a run writes when it starts: its command, dim; a green tick, 256-colour orange, and its URL underlined. */
export function startLines(process: ProjectProcess): string {
  let out = `\u001b[2m$ ${process.command}\u001b[0m\r\n`;
  out += `\u001b[1;32m✓\u001b[0m ${process.name} \u001b[38;5;208mready\u001b[0m`;
  if (process.url !== undefined) out += ` on \u001b[4;36m${process.url}\u001b[0m`;
  out += "\r\n\u001b[33mwaiting for changes…\u001b[0m\r\n";
  return out;
}

/** A process to {@link FakeProcesses.seed}, `idle` and created at 0 unless told otherwise. */
export function fakeProcess(
  id: string,
  projectId: string,
  name: string,
  command: string,
  o: { state?: ProjectProcessState; folder?: string; url?: string; rev?: number; exitCode?: number } = {},
): ProjectProcess {
  const state = o.state ?? "idle";
  return {
    id,
    projectId,
    rev: o.rev ?? 1,
    name,
    command,
    ...(o.folder === undefined ? {} : { folder: o.folder }),
    ...(o.url === undefined ? {} : { url: o.url }),
    createdAt: 0,
    state,
    ...(state === "running" ? { pid: 4_000 } : {}),
    ...(o.exitCode === undefined ? {} : { exitCode: o.exitCode }),
  };
}

/**
 * The screen of a terminal as `process.output` gives it (the engine's `outputBuffer`): escape sequences dropped, a
 * carriage return overwrites its line, and the line still being written last (none when the screen ends in a newline).
 */
export function plainLines(screen: string): string[] {
  const clean = screen.replace(/\u001b\][^\u0007\u001b]*(\u0007|\u001b\\)/g, "").replace(/\u001b\[[0-?]*[ -/]*[@-~]/g, "").replace(/\u001b[@-_]/g, "");
  const lines = clean.split(/\r?\n/).map((line) => {
    const parts = line.split("\r");
    return parts[parts.length - 1]!;
  });
  if (lines[lines.length - 1] === "") lines.pop();
  return lines;
}

function isAlive(run: Run): boolean {
  return run.process.state === "running" || run.process.state === "stopping";
}

/** `process` without what belongs to its last run: a new one fills them. */
function withoutRun(process: ProjectProcess): ProjectProcess {
  const { pid: _pid, exitCode: _code, startedAt: _started, endedAt: _ended, ...rest } = process;
  return rest;
}

function sameName(a: string, b: string): boolean {
  return a.toLowerCase() === b.toLowerCase();
}

function blankless(value: string | undefined): string | undefined {
  const trimmed = value?.trim() ?? "";
  return trimmed === "" ? undefined : trimmed;
}

function separator(now: number): string {
  return `\r\n\u001b[2m── Restarted · ${now} ──\u001b[0m\r\n\r\n`;
}

function concat(a: Uint8Array, b: Uint8Array): Uint8Array {
  const out = new Uint8Array(a.length + b.length);
  out.set(a);
  out.set(b, a.length);
  return out;
}

/** A refusal whose `detail` is the catalog's text `code` (in English, as the engine writes it) with string `args`. */
function refusal(code: ConstructorParameters<typeof FakeRpcError>[0], message: string, textCode: string, args: Readonly<Record<string, string>> = {}): FakeRpcError {
  return new FakeRpcError(code, message, { detail: catalogText(textCode, args) });
}

/** The engine's catalog text `code`, filled with `args`: its English, from the table the build generates. */
export function catalogText(code: string, args: Readonly<Record<string, string>> = {}): Text {
  const template = GENERATED_ENGINE_TEXTS.englishTemplates.get(code) ?? code;
  const text = template.replace(/\{([a-z0-9_]+)\}/g, (whole, name: string) => args[name] ?? whole);
  const entries = Object.entries(args);
  return entries.length === 0 ? { code, text } : { code, args: new Map(entries.map(([name, value]) => [name, KoeValue.str(value)])), text };
}
