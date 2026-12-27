import { type ChildProcessWithoutNullStreams, execFileSync, spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { homedir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import type { EngineCommand, EngineEvent, VoiceEngineConnection } from "../../src/adapter/VoiceEngineProtocol";

/** `desktop/`, from `packages/voice/testFixtures/adapter`. */
const desktop = resolve(import.meta.dirname, "..", "..", "..", "..");

/** Android's test WAVs. */
export const ANDROID_VOICE_WAVS = resolve(desktop, "..", "android", "app", "src", "androidTest", "assets", "voice");

/**
 * The folders the models are looked up in, as the crate's real-model tests: `KOE_VOICE_MODELS`, the feasibility
 * check's cache and the folder of local copies.
 */
export function voiceModelDirs(env: NodeJS.ProcessEnv = process.env): string[] {
  const dirs = env["KOE_VOICE_MODELS"] ? [env["KOE_VOICE_MODELS"]] : [];
  return [...dirs, join(homedir(), ".cache/koecode-desktop/voice-models"), join(homedir(), ".cache/koecode-spike/models")];
}

/** Whether one of `dirs` holds the folder `dirName` (a model the bridge can load). */
export function hasModel(dirName: string, dirs: readonly string[] = voiceModelDirs()): boolean {
  return dirs.some((dir) => existsSync(join(dir, dirName)));
}

/** Where cargo builds: `CARGO_TARGET_DIR`, else `$KOECODE_BUILD_DIR/cargo-target` (as scripts/check.sh), else `target`. */
function cargoTargetDir(env: NodeJS.ProcessEnv): string {
  if (env["CARGO_TARGET_DIR"]) return env["CARGO_TARGET_DIR"];
  const buildDir = env["KOECODE_BUILD_DIR"];
  return buildDir ? join(buildDir, "cargo-target") : join(desktop, "target");
}

/** Builds `koe-voice-bridge` (feature `dev`; incremental) and returns its path; `KOE_VOICE_BRIDGE` when set. */
export function voiceBridgeBinary(env: NodeJS.ProcessEnv = process.env): string {
  if (env["KOE_VOICE_BRIDGE"]) return env["KOE_VOICE_BRIDGE"];
  const target = cargoTargetDir(env);
  try {
    execFileSync("cargo", ["build", "--locked", "-p", "koe-voice", "--features", "dev", "--bin", "koe-voice-bridge"], {
      cwd: desktop,
      env: { ...env, CARGO_TARGET_DIR: target },
      stdio: ["ignore", "pipe", "pipe"],
      encoding: "utf8",
    });
  } catch (e) {
    throw new Error(`koe-voice-bridge did not build:\n${(e as { stderr?: string }).stderr ?? String(e)}`);
  }
  return join(target, "debug", process.platform === "win32" ? "koe-voice-bridge.exe" : "koe-voice-bridge");
}

/** How the bridge plays its WAV. */
export interface StdioVoiceEngineOptions {
  /** Only the first capture is the WAV; the later ones are silence until they stop (`--once`). */
  readonly once?: boolean;
  /** The silence after the WAV in each capture (`--trail-ms`; the bridge's 2500 otherwise). */
  readonly trailMs?: number;
}

/**
 * The real engine (`koe-voice-bridge`: the real services over a WAV, outputs without a device) as a
 * {@link VoiceEngineConnection}: one JSON per line both ways. Its events arrive on Node's own callbacks, outside the
 * voice loop, as the plugin's channel delivers them in the app.
 */
export class StdioVoiceEngine implements VoiceEngineConnection {
  readonly events: EngineEvent[] = [];
  /** When each of {@link events} arrived (`Date.now()`), by index. */
  readonly eventTimes: number[] = [];
  /** The commands sent to it, in order. */
  readonly commands: EngineCommand[] = [];
  /** When each of {@link commands} was sent (`Date.now()`), by index. */
  readonly commandTimes: number[] = [];
  readonly stderr: string[] = [];
  private readonly child: ChildProcessWithoutNullStreams;
  private onEvent: ((event: EngineEvent) => void) | null = null;

  constructor(
    wav: string,
    modelDirs: readonly string[] = voiceModelDirs(),
    binary: string = voiceBridgeBinary(),
    options: StdioVoiceEngineOptions = {},
  ) {
    const args = [
      "--wav",
      wav,
      ...(options.once === true ? ["--once"] : []),
      ...(options.trailMs === undefined ? [] : ["--trail-ms", String(options.trailMs)]),
      ...modelDirs.flatMap((dir) => ["--models", dir]),
    ];
    this.child = spawn(binary, args, { stdio: ["pipe", "pipe", "pipe"] });
    createInterface({ input: this.child.stdout }).on("line", (line) => {
      const event = JSON.parse(line) as EngineEvent;
      this.events.push(event);
      this.eventTimes.push(Date.now());
      this.onEvent?.(event);
    });
    createInterface({ input: this.child.stderr }).on("line", (line) => this.stderr.push(line));
  }

  send(command: EngineCommand): void {
    this.commands.push(command);
    this.commandTimes.push(Date.now());
    this.child.stdin.write(`${JSON.stringify(command)}\n`);
  }

  subscribe(onEvent: (event: EngineEvent) => void): void {
    this.onEvent = onEvent;
  }

  /** Ends the bridge (it shuts the engine down when its input ends). */
  async close(): Promise<void> {
    const exited = new Promise<void>((resolve) => this.child.once("exit", () => resolve()));
    this.child.stdin.end();
    const killer = setTimeout(() => this.child.kill(), 5_000);
    await exited;
    clearTimeout(killer);
  }
}
