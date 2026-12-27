import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { accessSync, constants, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, type SessionRef, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { type Plan, type PlanStatus, type PlanUpsert, RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { PlanDetail, PlanTabModel, organizationFeature } from "../src/index";

/*
 * A session creates a plan with one checkpoint. The tab launches it, accepts the work and integrates it into a temporary repository.
 * At each step the app's plan is the one `plan.get` gives another client: zero
 * differences. And so is the plan made only from the `plan.upsert` events the app received, folded from the
 * first one (the create's): the state follows the events alone. (The app's held plan also asks `plan.get`
 * again when the plan's status changes, for the folder overlaps the event does not carry.)
 */

/** How long the step agent may take. */
const AGENT_MS = 120_000;
/** The app's plan equals another client's within this once the engine settles. */
const SAME_MS = 3_000;

const composition = composeApp([coreFeature, organizationFeature]);

let engines: RealEngines | undefined;
let A: RealEngine;
/** One bridge per client: a bridge holds one connection to each engine. */
const bridges: BridgeTransport[] = [];
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
/** Another client of the engine, with the app's composition. */
let other: { readonly connections: EngineConnections; readonly client: ClientStore; readonly dispatcher: ClientDispatcher } | undefined;
let tab: PlanTabModel | undefined;
let work: string;
let repo: string;
let mcpOut: string;
let projectId: string;
let ref: SessionRef;
let planId: string | undefined;
/** The plan as the `plan.upsert` events alone make it, from the first one. */
let folded: PlanDetail | undefined;
/** The statuses the events brought, in order, each once in a row. */
const statuses: PlanStatus[] = [];
const upserts: PlanUpsert[] = [];
const log: string[] = [];

const GIT_IDENTITY = { GIT_AUTHOR_NAME: "KoeCode Test", GIT_AUTHOR_EMAIL: "test@koecode.invalid", GIT_COMMITTER_NAME: "KoeCode Test", GIT_COMMITTER_EMAIL: "test@koecode.invalid" };

/** The same fake Claude plays the session and the agent of its step. */
function agentsScript(out: string): unknown {
  const mcp = (name: string, args: Record<string, unknown>) => ({ mcp: { out, calls: [{ name, arguments: args }] } });
  return {
    turns: [[
      { print: "\r\n● ok\r\n" },
      mcp("create_plan", { title: "Hola Linux", steps: [{ title: "Saludar", checkpoint: true }] }),
      { say: "Hecho." },
      { hook: "Stop", fields: { stop_hook_active: false } },
    ]],
    print_mode: {
      steps: [
        { write: { path: "{{cwd}}/app/hola.txt", text: "hola desde Linux\n" } },
        mcp("finish_step", { outcome: "done", done: "Hecho: hola.txt", deviations: "Ninguna.", doubts: "Ninguna.", next: "Nada." }),
      ],
    },
  };
}

/**
 * The PATH of the engines without any folder that has a `claude`: the harness puts the fake's first, and this
 * makes sure the real CLI of this machine cannot run a plan agent even if a login shell reorders the PATH.
 */
function pathWithoutClaude(path: string): string {
  return path
    .split(delimiter)
    .filter((dir) => {
      try {
        accessSync(join(dir, "claude"), constants.X_OK);
        return false;
      } catch {
        return true;
      }
    })
    .join(delimiter);
}

function git(dir: string, ...args: string[]): string {
  return execFileSync("git", ["-C", dir, "-c", "commit.gpgsign=false", ...args], { env: { ...process.env, ...GIT_IDENTITY }, encoding: "utf8" }).trim();
}

beforeAll(async () => {
  const binary = bridgeBinary();
  work = mkdtempSync(join(tmpdir(), "koe-e4-plan-"));
  repo = join(work, "repo");
  mkdirSync(join(repo, "app"), { recursive: true });
  writeFileSync(join(repo, "README.md"), "repo\n");
  writeFileSync(join(repo, "app", "README.md"), "app\n");
  git(repo, "init", "-q", "-b", "main");
  git(repo, "add", "-A");
  git(repo, "commit", "-q", "-m", "init");
  mcpOut = join(work, "agents-mcp.jsonl");
  const script = join(work, "agents.json");
  writeFileSync(script, JSON.stringify(agentsScript(mcpOut)));

  engines = await startEngines(1, { env: { ...process.env, ...GIT_IDENTITY, FAKECLAUDE_SCRIPT: script, PATH: pathWithoutClaude(process.env["PATH"] ?? "") } });
  [A] = engines.engines as [RealEngine];
  // `worktree_root` in a temporary folder: the plans' settings are read when the engine starts. Without the disk check
  // (`min_free_disk_gb` negative, as the engine's own tests): the plan would wait or pause on a host short of disk.
  mkdirSync(join(A.dataDir, "plans"), { recursive: true });
  writeFileSync(
    join(A.dataDir, "plans", "settings.json"),
    JSON.stringify({ worktree_root: join(work, "worktrees"), agent_timeout_minutes: 15, min_free_disk_gb: -1 }),
  );
  await A.stop();
  await A.start();

  await A.clientJson("project", "create", "plan-e2e", repo);
  const session = await A.clientJson<{ id: string; project_id: string }>("session", "create", "plan-e2e", "--name", "p-1");
  projectId = session.project_id;
  ref = { engineId: OWN_ENGINE_ID, sessionId: session.id };

  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const connect = async (deviceName: string) => {
    const bridge = BridgeTransport.start({ binary, deviceName });
    bridges.push(bridge);
    const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
    registry.setOwnSocket(A.socket);
    const connections = EngineConnections.create({
      registry,
      dialer: new TransportDialer(bridge),
      client: () => composition.protocol.describe({ deviceName, appVersion: "0.0.0" }),
      deviceRpc: composition.protocol.deviceRpc.answer,
      logger,
    });
    const client = ClientStore.following(connections, registry, { logger, os: hostOs() });
    return { connections, client, dispatcher: new ClientDispatcher(client, { logger }) };
  };
  ({ connections, client, dispatcher } = await connect("Vitest (E-4 plan)"));
  other = await connect("Vitest (E-4 plan, other client)");
  other.connections.start();
  client.onEvent(OWN_ENGINE_ID, (_engineId, event) => {
    if (event.kind !== "event") return;
    const message = event.frame.message;
    if (message.type !== "plan.upsert") return;
    // The session creates only one plan in this project.
    if (planId === undefined && message.projectId === projectId) planId = message.plan.id;
    if (message.plan.id !== planId) return;
    upserts.push(message);
    folded = (folded ?? new PlanDetail({ ...message.plan, steps: [] }, [])).upsert(message);
    if (statuses.at(-1) !== message.plan.status) statuses.push(message.plan.status);
  });
  connections.start();
  tab = new PlanTabModel(client, dispatcher, ref);
  await within(30_000, "the other client connected", () => other?.client.store(OWN_ENGINE_ID)?.state.value.role !== undefined);
}, 15 * 60_000);

afterAll(async () => {
  tab?.dispose();
  for (const each of [{ connections, client }, other]) {
    each?.connections?.stop();
    each?.client?.close();
  }
  await Promise.all(bridges.map((bridge) => bridge.stop()));
  await engines?.cleanup();
  if (work !== undefined) rmSync(work, { recursive: true, force: true });
}, 120_000);

describe("a plan with a checkpoint against a real engine", () => {
  it("shows the plan the session creates as the other client sees it", async () => {
    showLogOnFailure();
    await within(30_000, "the Plan tab loaded", () => tab!.view.value.loaded);
    await within(30_000, "the session ready", () => client!.state.value.session(ref)?.status === "running" && client!.state.value.session(ref)?.activity === "idle");
    await A.rpc("session.send", { session_id: ref.sessionId, message_id: randomUUID(), text: "Prepara el plan." });
    await within(30_000, "the plan in the tab", () => planId !== undefined && appPlan()?.id === planId && appPlan()?.steps?.length === 1);
    const plan = await sameAsOtherClient("created");
    expect(plan.status).toBe("drafting");
    expect(plan.steps?.map((step) => step.title)).toEqual(["Saludar"]);
  });

  it("launches the plan and follows it until the checkpoint", async () => {
    showLogOnFailure();
    const started = await tab!.control(planId!, "start");
    expect(started.kind).toBe("done");
    await within(SAME_MS, "the plan running", () => appPlan()?.status !== "drafting");
    await sameAsOtherClient("launched");
    await within(AGENT_MS, "the step stopped", () => appPlan()?.steps?.[0]?.status === "stopped");
    const plan = await sameAsOtherClient("stopped");
    expect(plan.status).toBe("needs_attention");
  }, 3 * AGENT_MS);

  it("accepts the checkpoint and the plan completes", async () => {
    showLogOnFailure();
    const step = appPlan()!.steps![0]!;
    const accepted = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.PlanAnswerStep, { planId: planId!, stepId: step.id });
    expect(accepted.kind).toBe("done");
    await within(SAME_MS, "the plan completed", () => appPlan()?.status === "completed");
    const plan = await sameAsOtherClient("completed");
    expect(plan.steps![0]!.status).toBe("done");
  });

  it("integrates it: the plan is merged and its work is in the repository", async () => {
    showLogOnFailure();
    // No review covers the change, so the tab asks for explicit acceptance before integrating.
    await tab!.control(planId!, "integrate");
    expect(tab!.unreviewed.value).toBe(planId);
    const integrated = await tab!.control(planId!, "integrate", { acceptUnreviewed: true });
    expect(integrated.kind).toBe("done");
    await within(AGENT_MS, "the plan merged", () => appPlan()?.status === "merged");
    expect((await sameAsOtherClient("merged")).status).toBe("merged");
    expect(git(repo, "show", "main:app/hola.txt")).toBe("hola desde Linux");
  });

  it("the app's plan went drafting → running → needs_attention → running → completed → merged following the plan.upsert events", () => {
    showLogOnFailure();
    const order: PlanStatus[] = ["drafting", "running", "needs_attention", "running", "completed", "merged"];
    expect(statuses).toEqual(order);
    expect(upserts.length).toBeGreaterThan(order.length);
  });

  it("both agents used the engine's MCP tools", () => {
    showLogOnFailure();
    const tools = readFileSync(mcpOut, "utf8")
      .split("\n")
      .filter((line) => line.trim() !== "")
      .map((line) => JSON.parse(line) as { tool?: string; error?: unknown; failure?: string })
      .filter((exchange) => exchange.tool !== undefined);
    expect(tools.map((exchange) => exchange.tool)).toEqual(["create_plan", "finish_step"]);
    expect(tools.every((exchange) => exchange.error === undefined && exchange.failure === undefined)).toBe(true);
    if (process.env["KOE_REAL_VERBOSE"] === "1") console.info(`statuses: ${statuses.join(" → ")}; upserts: ${upserts.length}`);
  });
});

function appPlan(): Plan | undefined {
  return tab!.view.value.detail?.plan;
}

/** `plan.get` by the other client. */
async function otherClientPlan(): Promise<Plan> {
  const got = await other!.dispatcher.request(OWN_ENGINE_ID, RpcMethods.PlanGet, { planId: planId! });
  if (got.kind !== "done") throw new Error(`plan.get: ${JSON.stringify(got)}`);
  return got.value.plan;
}

/**
 * The app's plan, and the one the events alone make, are the other client's `plan.get`. While the
 * agents work the plan may move between the two reads: it is read again until both sides meet.
 */
async function sameAsOtherClient(step: string): Promise<Plan> {
  let theirs: Plan | undefined;
  const deadline = Date.now() + AGENT_MS;
  while (Date.now() < deadline) {
    theirs = await otherClientPlan();
    const expected = theirs;
    try {
      await within(SAME_MS, step, () => isEqual(appPlan(), expected) && isEqual(folded?.plan, expected));
      return expected;
    } catch {
      // Moved meanwhile: read it again.
    }
  }
  expect(appPlan(), `${step}: the Plan tab's plan`).toEqual(theirs);
  expect(folded?.plan, `${step}: the plan of the events alone`).toEqual(theirs);
  return theirs!;
}

function isEqual(a: unknown, b: unknown): boolean {
  try {
    expect(a).toEqual(b);
    return true;
  } catch {
    return false;
  }
}

/** Waits until `predicate` holds over the app's state, within `ms`. */
function within(ms: number, what: string, predicate: () => boolean): Promise<void> {
  if (predicate()) return Promise.resolve();
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      stop();
      reject(new Error(`not within ${ms} ms: ${what}`));
    }, ms);
    const check = () => {
      if (!predicate()) return;
      clearTimeout(timer);
      stop();
      resolve();
    };
    const stops = [client!.state.subscribe(check), tab!.view.subscribe(check)];
    const stop = () => {
      for (const s of stops) s();
    };
  });
}

function showLogOnFailure(): void {
  onTestFailed(() => {
    console.error(log.slice(-60).join("\n"));
    console.error(`statuses: ${statuses.join(" → ")}`);
    const plan = appPlan();
    if (plan !== undefined) console.error(`steps: ${JSON.stringify(plan.steps)}`);
    console.error(`engine log: ${A?.log}`);
  });
}
