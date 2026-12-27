/*
 * One state per engine of Koe: its open escalations, «Pausar a Koe» and its agent. Koe's band menu and Koe's
 * settings all read it, so a change from anywhere shows the same everywhere. It is made of held lists (`@koe/state`), kept by
 * the engine's events (`decision.upsert`, `decision.removed`, `decision.paused`, `session.upsert` of Koe) and
 * loaded again by the store on every connection and after a gap. They are held for as long as the app runs, for
 * every engine ({@link KoeStateKeeper}). The pause comes with the escalations (`decision.list`
 * `koe_paused`) and changes with `decision.paused`.
 */
import type { EngineId } from "@koe/koewire-client";
import { useClientState } from "@koe/shell";
import { type ClientState, type ClientStore, type ClientDispatcher, type HeldListKind, isKoe } from "@koe/state";
import {
  type Decision,
  type DecisionListParams,
  type DecisionListResult,
  type Frame,
  type KoeAgentOption,
  type KoeAgentParams,
  type KoeAgentResult,
  type KoeAgentState,
  RpcMethods,
  type Session,
} from "@koecode/koewire";
import { sessionAgentId } from "../sessionAgent";

/** The open items of Koe's inbox and «Pausar a Koe». */
export interface DecisionInbox {
  /** Open only, in the engine's order: blocking first, then oldest. */
  readonly decisions: readonly Decision[];
  /** «Pausar a Koe» is on (`decision.list` `koe_paused`, then `decision.paused`). */
  readonly koePaused: boolean;
}

/** The engine's order of open items: blocking first, then the oldest. */
export function inboxOrder(a: Decision, b: Decision): number {
  const blocking = Number(b.urgency === "blocking") - Number(a.urgency === "blocking");
  return blocking !== 0 ? blocking : a.createdAt - b.createdAt;
}

/** `inbox` after `frame`; null when the frame is not about it. */
export function reduceInbox(inbox: DecisionInbox, frame: Frame): DecisionInbox | null {
  const message = frame.message;
  switch (message.type) {
    case "decision.upsert": {
      const item = message.decision;
      const others = inbox.decisions.filter((d) => d.id !== item.id);
      // An item answered, resolved or withdrawn leaves the inbox at once.
      const decisions = item.status === "open" ? [...others, item].sort(inboxOrder) : others;
      return { ...inbox, decisions };
    }
    case "decision.removed":
      return { ...inbox, decisions: inbox.decisions.filter((d) => d.id !== message.decisionId) };
    case "decision.paused":
      return { ...inbox, koePaused: message.koePaused };
    default:
      return null;
  }
}

/** Koe's inbox of an engine: one list, keyed by nothing. */
export const DECISION_INBOX: HeldListKind<null, DecisionListParams, DecisionListResult, DecisionInbox> = {
  id: "koe.decisions",
  method: RpcMethods.DecisionList,
  keyOf: () => "",
  params: () => ({}),
  fromResult: (result) => ({ decisions: result.decisions.filter((d) => d.status === "open"), koePaused: result.koePaused }),
  reduce: (inbox, frame) => reduceInbox(inbox, frame),
};

/** Koe's agent and the agents that could run it, each with its state here, as the engine gives them. */
export interface KoeAgentChoice {
  /** The catalogue id of Koe's agent; undefined while none is saved. */
  readonly agent: string | undefined;
  /** The state of {@link agent}. */
  readonly state: KoeAgentState | undefined;
  /** The agents the engine lists, in its order: the only ones the picker shows. */
  readonly agents: readonly KoeAgentOption[];
}

/**
 * `choice` after `frame`: the engine tells a change of Koe's agent as `session.upsert` of Koe with its new agent;
 * that agent's state is the one the list gives. Null when the frame is not about it.
 */
export function reduceKoeAgent(choice: KoeAgentChoice, frame: Frame): KoeAgentChoice | null {
  const message = frame.message;
  if (message.type !== "session.upsert" || !isKoe(message.session)) return null;
  const agent = sessionAgentId(message.session);
  if (agent === null || agent === choice.agent) return null;
  return { ...choice, agent, state: choice.agents.find((option) => option.agent === agent)?.state };
}

/** Follow Koe's session upserts and refresh the choices when agent settings open. */
export const KOE_AGENT: HeldListKind<null, KoeAgentParams, KoeAgentResult, KoeAgentChoice> = {
  id: "koe.agent",
  method: RpcMethods.KoeAgent,
  keyOf: () => "",
  params: () => ({}),
  fromResult: (result) => ({ agent: result.agent, state: result.state, agents: result.agents }),
  reduce: (choice, frame) => reduceKoeAgent(choice, frame),
};

/** The lists, in the order they load. */
export const KOE_LISTS: readonly HeldListKind<null>[] = [DECISION_INBOX, KOE_AGENT];

/** What the app knows of an engine's Koe: its session, its inbox, its pause and its agent. */
export interface KoeState {
  readonly engineId: EngineId;
  /** The engine said what it is at least once: its Koe can be created and shown. */
  readonly offersKoe: boolean;
  /** Koe's session, when the engine has one. */
  readonly koe: Session | undefined;
  /** The open items; empty until loaded. */
  readonly decisions: readonly Decision[];
  /** «Pausar a Koe» is on; undefined until loaded. */
  readonly paused: boolean | undefined;
  /** Koe's agent and the agents that could run it; undefined until loaded. */
  readonly agent: KoeAgentChoice | undefined;
}

/** Engine `engineId`'s {@link KoeState} in `state`; undefined when the engine is not in the registry. */
export function koeState(state: ClientState, engineId: EngineId): KoeState | undefined {
  const engine = state.engine(engineId);
  if (engine === undefined) return undefined;
  const inbox = engine.state.heldList(DECISION_INBOX, null);
  return {
    engineId,
    offersKoe: engine.offers(RpcMethods.KoeEnsure),
    koe: [...engine.state.sessions.values()].find(isKoe),
    decisions: inbox?.decisions ?? [],
    paused: inbox?.koePaused,
    agent: engine.state.heldList(KOE_AGENT, null),
  };
}

/** {@link koeState} of `engineId`, read again whenever the engines change. */
export function useKoeState(engineId: EngineId): KoeState | undefined {
  return koeState(useClientState(), engineId);
}

/**
 * Keeps {@link KOE_LISTS} held on every engine that may load them, for as long as the app runs (not per screen:
 * the inbox and Settings read the same lists, and one screen leaving must not let them go for the other). It
 * loads a list once per connection the engine offers it on; then the store keeps it and loads it again by itself
 * on the next connections and after a gap. A load that fails is tried again on the engine's next connection.
 */
export class KoeStateKeeper {
  private readonly client: ClientStore;
  private readonly dispatcher: ClientDispatcher;
  /** What was asked of each engine, by list, on the connection it was asked on. */
  private readonly asked = new Map<string, unknown>();
  private stop: (() => void) | null = null;

  constructor(client: ClientStore, dispatcher: ClientDispatcher) {
    this.client = client;
    this.dispatcher = dispatcher;
  }

  /** Starts keeping the lists; the function returned stops it. */
  start(): () => void {
    this.stop?.();
    const unsubscribe = this.client.state.subscribe((state) => this.check(state));
    this.check(this.client.state.value);
    this.stop = unsubscribe;
    return () => {
      unsubscribe();
      this.stop = null;
    };
  }

  private check(state: ClientState): void {
    for (const engine of state.engines) {
      if (!engine.isConnected) continue;
      for (const kind of KOE_LISTS) {
        if (!this.client.canCall(engine.engineId, kind.method)) continue;
        if (engine.state.heldList(kind, null) !== undefined) continue;
        const key = `${engine.engineId}\n${kind.id}`;
        // The connection (its host state) it was asked on: once per connection.
        if (this.asked.get(key) === engine.host) continue;
        this.asked.set(key, engine.host);
        void this.dispatcher.loadList(engine.engineId, kind, null);
      }
    }
  }
}
