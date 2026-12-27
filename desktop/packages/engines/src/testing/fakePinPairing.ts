/*
 * Pairing by PIN on the fake engine: `pairing.pin_exchange` and `pairing.pin_confirm` as the engine does them
 * (engine/internal/server/methods.go and internal/pairing/pin.go): the engine is the responder B of the CPace
 * exchange, one pending exchange per connection, five failures close the window. It can also answer as a machine in
 * the middle or a lying engine would, for the checks of the client.
 *
 * The fake engine answers nothing but `pairing.claim` before a client is trusted, so the domain also stands in front
 * of it: the tests give it to `new FakeEngine({ domains: [pins] })` and listen with `pins.listener(engine)`, which
 * answers the two PIN methods on connections not yet trusted and hands everything else to the engine. Nothing here
 * ships in the app.
 */
import {
  type EngineListener,
  type EngineSocket,
  type FakeConnection,
  type FakeDomain,
  type FakeEngine,
  type FakeEngineContext,
  type FakeMethodHandler,
  FakeRpcError,
  NO_ANSWER,
  type RpcFields,
  fakeMethod,
} from "@koe/testing";
import { type PairingPinExchangeParams, type Rpc, RpcMethods, decodeFrame, frameOf } from "@koecode/koewire";
import { InvalidShareError, PinResponder, SHARE_SIZE } from "../pairing/PinExchange";

/**
 * How the engine answers a right exchange:
 * - `honest`: its `Tb` and the certificate it serves;
 * - `wrong_confirmation`: a `Tb` with one bit changed;
 * - `other_certificate`: its `Tb`, but {@link FakePinPairing.otherCertificate} as `engine_certificate`;
 * - `low_order_share`: an all-zero share to `pairing.pin_exchange` (whatever the PIN, a useless key);
 * - `impostor`: a machine in the middle playing the engine with its PIN guess: it accepts any `Ta` and answers a `Tb`
 *   of random bytes.
 */
export type PinAnswer = "honest" | "wrong_confirmation" | "other_certificate" | "low_order_share" | "impostor";

/** The certificates of a connection as the engine sees them in its TLS. */
export interface EngineView {
  readonly server: Uint8Array;
  readonly client: Uint8Array;
}

/** One `pairing.pin_exchange` the engine received, as it came (to check that the PIN never travels). */
export interface ReceivedExchange {
  readonly connection: FakeConnection;
  readonly params: PairingPinExchangeParams;
}

export class FakePinPairing implements FakeDomain {
  readonly id = "pin-pairing";
  /** Its handlers; a test may replace one (an engine that answers otherwise) or {@link hold} it. */
  readonly methods: Record<string, FakeMethodHandler>;

  /** The window's PIN; null while no window was opened with {@link open}. */
  pin: string | null = null;
  /** The certificates the engine sees on every connection (a machine in the middle shows it other ones). */
  view: EngineView;
  answer: PinAnswer = "honest";
  /** What `other_certificate` hands over. */
  otherCertificate: Uint8Array = new Uint8Array([0x30, 0x00]);
  /** When set, every `pairing.pin_exchange` is `rate_limited` with this wait. */
  rateLimitedFor: number | null = null;
  /** Failed attempts on the current window; five close it. */
  failures = 0;
  readonly maxFailures: number;

  /** Every call of the two PIN methods received, in order (as they came, to look for the PIN in them). */
  readonly calls: Rpc[] = [];
  /** Every `pairing.pin_exchange` received, in order. */
  readonly exchanges: ReceivedExchange[] = [];
  /** Every `pairing.pin_confirm` answered, in order: the client's `Ta`, and the `Tb` sent when it paired. */
  readonly confirmations: { readonly ta: Uint8Array; readonly tb: Uint8Array | null }[] = [];

  private engine: FakeEngine | null = null;
  private readonly pending = new Map<FakeConnection, PinResponder>();

  constructor(view: EngineView, o: { maxFailures?: number } = {}) {
    this.view = view;
    this.maxFailures = o.maxFailures ?? 5;
    const M = RpcMethods;
    this.methods = {
      [M.PairingPinExchange.name]: fakeMethod(M.PairingPinExchange, (params, ctx) => {
        this.exchanges.push({ connection: ctx.connection, params });
        if (ctx.engine.pairingWindow === null || this.pin === null) return new FakeRpcError("pairing_closed", "no pairing window open");
        if (this.rateLimitedFor !== null) {
          return new FakeRpcError("rate_limited", "too many pairing attempts", { retryAfterMs: this.rateLimitedFor });
        }
        const previous = this.pending.get(ctx.connection);
        if (previous !== undefined) {
          this.pending.delete(ctx.connection);
          this.fail();
          return new FakeRpcError("invalid_params", "a PIN exchange is already pending on this connection");
        }
        let responder: PinResponder;
        try {
          responder = PinResponder.create(this.pin, this.view.server, this.view.client, params.sid, params.share);
        } catch (e) {
          if (e instanceof InvalidShareError) return new FakeRpcError("invalid_params", e.message);
          throw e;
        }
        // Counted before the PIN is used: only pin_confirm settles it.
        this.pending.set(ctx.connection, responder);
        return { share: this.answer === "low_order_share" ? new Uint8Array(SHARE_SIZE) : responder.share };
      }),
      [M.PairingPinConfirm.name]: fakeMethod(M.PairingPinConfirm, ({ confirmation }, ctx) => {
        const responder = this.pending.get(ctx.connection);
        if (responder === undefined) return new FakeRpcError("invalid_params", "no PIN exchange pending on this connection");
        this.pending.delete(ctx.connection);
        if (ctx.engine.pairingWindow === null) {
          responder.verify(confirmation);
          this.confirmations.push({ ta: confirmation, tb: null });
          return new FakeRpcError("pairing_closed", "the pairing window closed");
        }
        let tb = responder.verify(confirmation);
        if (tb === null && this.answer === "impostor") tb = crypto.getRandomValues(new Uint8Array(64));
        if (tb === null) {
          this.confirmations.push({ ta: confirmation, tb: null });
          this.fail();
          return new FakeRpcError("invalid_credentials", "invalid credentials");
        }
        ctx.engine.closePairing();
        this.pin = null;
        ctx.engine.paired = true;
        ctx.connection.pairedAs = [...this.exchanges].reverse().find((x) => x.connection === ctx.connection)?.params.deviceName ?? null;
        if (this.answer === "wrong_confirmation") tb[0] = tb[0]! ^ 1;
        this.confirmations.push({ ta: confirmation, tb });
        return {
          deviceId: crypto.randomUUID(),
          engineCertificate: this.answer === "other_certificate" ? this.otherCertificate : this.view.server,
          engine: ctx.engine.engine,
          confirmation: tb,
        };
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** Never answers `method` (one of the two PIN methods): its calls time out, or wait for a cut. */
  hold(method: string): void {
    this.methods[method] = () => NO_ANSWER;
  }

  /**
   * The engine as a listener of the in-memory transport, with this domain in front: on a connection the engine does
   * not trust yet, the two PIN methods are answered here; everything else goes to the engine.
   */
  listener(engine: FakeEngine): EngineListener {
    return {
      accept: (socket: EngineSocket) => {
        const refused = engine.accept(socket);
        if (refused !== undefined) return refused;
        const connection = engine.connections.at(-1)!;
        const toEngine = socket.onFrame;
        socket.onFrame = (bytes) => {
          const decoded = decodeFrame(bytes);
          const message = decoded.ok ? decoded.frame.message : null;
          const handler = message?.type === "rpc" && !connection.authenticated ? this.methods[message.method] : undefined;
          if (message?.type !== "rpc" || handler === undefined) return toEngine(bytes);
          this.calls.push(message);
          void this.answerCall(engine, connection, message, handler);
        };
        return undefined;
      },
    };
  }

  private async answerCall(engine: FakeEngine, connection: FakeConnection, rpc: Rpc, handler: FakeMethodHandler): Promise<void> {
    const ctx: FakeEngineContext = {
      engine,
      connection,
      state: engine.state,
      emit: (message) => engine.emit(message),
      stream: (message) => engine.stream(message),
    };
    let answer: unknown;
    try {
      answer = await handler(rpc.params ?? new Map(), ctx);
    } catch (e) {
      if (!(e instanceof FakeRpcError)) throw e;
      answer = e;
    }
    if (answer === NO_ANSWER) return;
    if (answer instanceof FakeRpcError) {
      const error = {
        code: answer.code,
        message: answer.message,
        ...(answer.retryAfterMs === undefined ? {} : { retryAfterMs: answer.retryAfterMs }),
      };
      return connection.send(frameOf({ type: "rpc_result", id: rpc.id, error }));
    }
    connection.send(frameOf({ type: "rpc_result", id: rpc.id, result: answer as RpcFields }));
  }

  /** Opens a pairing window with `pin` (its link's token too, as `koecode pair`). */
  open(pin = "123456"): string {
    if (this.engine === null) throw new Error("FakePinPairing: not given to a FakeEngine");
    this.engine.openPairing();
    this.pin = pin;
    this.failures = 0;
    this.pending.clear();
    return pin;
  }

  private fail(): void {
    this.failures++;
    if (this.failures >= this.maxFailures) {
      this.engine?.closePairing();
      this.pin = null;
    }
  }
}
