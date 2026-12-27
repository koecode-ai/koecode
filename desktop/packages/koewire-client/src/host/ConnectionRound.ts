import { ConnectionError } from "../ConnectionError";
import { monotonicMs, NO_LOGGER } from "../ConnectionLogger";
import type { CandidateAttempt, FrameChannel, TransportDialer } from "../FrameChannel";
import { KoeWireSession, type SessionCandidate } from "../KoeWireSession";
import type { SessionContext } from "../SessionContext";
import type { Endpoint } from "./EngineRoutes";
import { BRIDGE_SETUP_MS, type PairingForward } from "./RemoteForwards";

interface Round {
  engineId: string;
  round: number;
  dialer: TransportDialer;
  direct: readonly Endpoint[];
  forward: PairingForward | null;
  pin: string;
  context: SessionContext;
  clock?: () => number;
  signal?: AbortSignal;
}

interface Candidate {
  endpoint: Endpoint | null;
  attempt?: CandidateAttempt;
  channel?: FrameChannel;
  greeting?: SessionCandidate;
  unsubscribe?: () => void;
  started?: boolean;
}

interface Winner {
  forward?: PairingForward;
  session: KoeWireSession;
  channel: FrameChannel;
}

function lost() {
  return ConnectionError.connectionLost("Connection ended");
}

/** One decision point. Scheduled directs count until they fail. The signal owns
 * the round even while the selected transport is installing its tunnel route. */
export function connectRound(o: Round): Promise<Winner> {
  const clock = o.clock ?? monotonicMs;
  const origin = clock();
  const log = o.context.logger ?? NO_LOGGER;
  const fields = { engine_id: o.engineId, round: o.round };
  log("connection_round", fields);
  const directs: Candidate[] = o.direct.map(endpoint => ({ endpoint }));
  const tunnel: Candidate = { endpoint: null };
  const pending = new Set(directs);
  if (o.forward) pending.add(tunnel);
  const timers = new Set<ReturnType<typeof setTimeout>>();
  const failures: ConnectionError[] = [];
  let stopWatchingBridge: (() => void) | undefined;
  let deadline = Infinity;
  let selected: Candidate | undefined;

  function report(c: Candidate, result: string, reason?: string) {
    const host = c.endpoint?.host;
    const destination = host === undefined ? { route: "tunnel" } : {
      route: "direct", host: /^[a-z0-9.:-]{1,253}$/i.test(host) ? host : "[invalid]", port: c.endpoint?.port,
    };
    log("connection_result", { ...fields, ...destination, result, reason });
  }

  return new Promise((resolve, reject) => {
    function schedule(at: number, task: () => void) {
      const timer = setTimeout(() => {
        timers.delete(timer);
        if (clock() < at) schedule(at, task);
        else task();
      }, Math.max(0, Math.ceil(at - clock())));
      timers.add(timer);
    }

    function dispose(c: Candidate) {
      pending.delete(c);
      c.unsubscribe?.();
      if (c.greeting) c.greeting.close();
      else c.attempt?.cancel();
      if (c === tunnel) {
        stopWatchingBridge?.();
        o.forward?.release();
      }
    }

    function clear(except?: Candidate) {
      for (const timer of timers) clearTimeout(timer);
      timers.clear();
      for (const c of pending) {
        if (c === except) continue;
        if (c.started) report(c, c.greeting ? "lost" : "cancel");
        dispose(c);
      }
    }

    function abort() {
      clear();
      reject(lost());
    }

    function finish(error: ConnectionError) {
      o.signal?.removeEventListener("abort", abort);
      clear();
      if (error.code === "all_pins_rejected") log("connection_control", { ...fields, action: "untrusted" });
      reject(error);
    }

    function failed(c: Candidate, cause: unknown) {
      if (!pending.has(c)) return;
      const error = cause instanceof ConnectionError ? cause : lost();
      report(c, error.kind === "pin_rejected" ? "pin" : error.code === "revoked" ? "revoked" :
        error.code === "greeting_timeout" ? "timeout" : c.greeting ? "drop" : "fail", error.kind);
      dispose(c);
      failures.push(error);
      if (selected || !error.reconnect) return finish(error);
      if (!pending.size) return finish(ConnectionError.exhausted(failures));
      if (pending.size === 1 && pending.has(tunnel)) {
        if (tunnel.greeting) void choose(tunnel);
        else void start(tunnel);
      }
    }

    async function choose(c: Candidate) {
      if (selected || !pending.has(c)) return;
      selected = c;
      clear(c);
      try {
        if (o.context.mode === "paired") await c.attempt!.adopt();
        if (!pending.has(c)) return;
        const session = c.greeting!.adopt();
        c.unsubscribe?.();
        pending.delete(c);
        o.signal?.removeEventListener("abort", abort);
        report(c, "win");
        if (c === tunnel) {
          stopWatchingBridge?.();
          stopWatchingBridge = o.forward?.onLost?.(() => session.bridgeLost());
        }
        const stop = session.state.subscribe(state => {
          if (state.kind !== "closed") return;
          stop();
          if (state.error) report(c, state.error.code === "revoked" ? "revoked" : "drop", state.error.kind);
          if (c === tunnel) {
            stopWatchingBridge?.();
            o.forward?.release();
          }
        });
        resolve({ session, channel: c.channel!, ...(c === tunnel && o.forward ? { forward: o.forward } : {}) });
      } catch (e) {
        failed(c, e);
      }
    }

    async function start(c: Candidate) {
      if (c.started || !pending.has(c)) return;
      c.started = true;
      report(c, "start");
      try {
        if (c.endpoint) {
          c.attempt = o.dialer.dialCandidate(o.engineId, { kind: "direct", host: c.endpoint.host, port: c.endpoint.port }, o.pin);
        } else {
          stopWatchingBridge = o.forward?.onLost?.(() => failed(c, lost()));
          schedule(clock() + BRIDGE_SETUP_MS, () => {
            if (!c.attempt) failed(c, ConnectionError.unreachable());
          });
          const port = await o.forward!.port();
          if (!pending.has(c)) return;
          if (!port) throw ConnectionError.unreachable();
          c.attempt = o.dialer.dialCandidate(o.engineId, { kind: "forward", port }, o.pin);
        }
        const channel = await c.attempt.opened;
        if (!pending.has(c)) return channel.close();
        c.channel = channel;
        const greeting = await KoeWireSession.prepare(channel, o.context);
        if (!pending.has(c)) return greeting.close();
        c.greeting = greeting;
        const state = greeting.state.value;
        if (state.kind === "closed") return failed(c, state.error);
        c.unsubscribe = greeting.state.subscribe(s => {
          if (s.kind === "closed") failed(c, s.error);
        });
        const now = clock();
        if (c !== tunnel) {
          // A delayed timer cannot extend the preference interval.
          const expired = tunnel.greeting && pending.has(tunnel) && now > deadline;
          return void choose(expired ? tunnel : c);
        }
        if (pending.size === 1) return void choose(c);
        deadline = now + 150;
        schedule(deadline, () => void choose(c));
      } catch (e) {
        failed(c, e);
      }
    }

    if (o.signal?.aborted) return abort();
    o.signal?.addEventListener("abort", abort, { once: true });
    if (!pending.size) return finish(ConnectionError.unreachable());
    directs.forEach((c, i) => {
      if (i === 0) void start(c);
      else schedule(origin + i * 250, () => void start(c));
    });
    if (o.forward && directs.length) schedule(origin + 400, () => void start(tunnel));
    else if (o.forward) void start(tunnel);
  });
}
