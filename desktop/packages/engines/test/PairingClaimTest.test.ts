/*
 * The PIN cases of Android's `connection/PairingClaimTest.kt`, with their names, against the fake engine's PIN domain
 * (the token ones are in @koe/koewire-client's). Android drives the engine frame by frame; here the fake engine answers as
 * the engine does, or as a machine in the middle or a lying engine would.
 */
import { ConnectionError, type KoeWireSession, hexToBytes } from "@koe/koewire-client";
import { type FakeMethodHandler, FakeRpcError } from "@koe/testing";
import { RpcMethods, base64Encode } from "@koecode/koewire";
import { beforeEach, describe, expect, it } from "vitest";
import { CONFIRMATION_SIZE, PinClaim, PinInitiator, SHARE_SIZE, SID_SIZE } from "../src/index";
import {
  APP_THROUGH_MITM,
  CLIENT,
  DIRECT,
  ENGINE_CERTIFICATE,
  ENGINE_SPKI,
  ENGINE_THROUGH_MITM,
  MITM_SPKI,
  RecordingLogger,
  connectionError,
  expectWiped,
  openUnauthenticated,
  pinRig,
} from "./pairingSupport";

const M = RpcMethods;

/** The PIN exchanges the claims made, to see them wiped. */
let exchanges: PinInitiator[] = [];

beforeEach(() => {
  exchanges = [];
});

function claim(
  session: KoeWireSession,
  pin: string,
  o: { certificates?: typeof DIRECT | null; expected?: string; logger?: RecordingLogger } = {},
) {
  return PinClaim.claim(session, pin, CLIENT, o.certificates === undefined ? DIRECT : o.certificates, hexToBytes(o.expected ?? ENGINE_SPKI), {
    ...(o.logger === undefined ? {} : { logger: o.logger.log }),
    exchangeOf: (p, server, client) => {
      const exchange = PinInitiator.create(p, server, client);
      exchanges.push(exchange);
      return exchange;
    },
  });
}

/** The calls of `method` the engine received. */
function callsOf(rig: Awaited<ReturnType<typeof pinRig>>, method: { name: string }) {
  return rig.pins.calls.filter((rpc) => rpc.method === method.name);
}

describe("PairingClaimTest (PIN)", () => {
  // --- The right PIN ------------------------------------------------------------------------

  it("theRightPinPairsByTheExchangeWithoutSendingIt", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    const session = await openUnauthenticated(rig);

    const result = await claim(session, "123456");

    const [exchange] = callsOf(rig, M.PairingPinExchange);
    expect(exchange!.params?.has("pin")).toBe(false);
    const params = rig.pins.exchanges[0]!.params;
    expect(params.sid).toHaveLength(SID_SIZE);
    expect(params.share).toHaveLength(SHARE_SIZE);
    expect(params.deviceName).toBe("dev-laptop");
    expect(params.client.kind).toBe("desktop_app");
    expect(rig.pins.confirmations[0]!.ta).toHaveLength(CONFIRMATION_SIZE);

    expect(result.deviceId).toEqual(expect.any(String));
    expect(result.certificate).toEqual(ENGINE_CERTIFICATE);
    expect(result.spkiSha256).toEqual(hexToBytes(ENGINE_SPKI));
    expect(result.engine).toEqual(rig.engine.engine);
    expectWiped(exchanges);
    session.close();
  });

  it("anEnginePinNeedsTheConnectionsCertificates", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    const session = await openUnauthenticated(rig);
    const error = await connectionError(claim(session, "123456", { certificates: null }));
    expect(error.kind).toBe("handshake_failed");
    await rig.transport.settle();
    expect(callsOf(rig, M.PairingPinExchange), "nothing is sent without the certificates").toEqual([]);
    session.close();
  });

  // --- A wrong PIN ----------------------------------------------------------------------------

  it("aWrongPinIsInvalidCredentials", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    const session = await openUnauthenticated(rig);
    const error = await connectionError(claim(session, "000000"));
    expect(error.kind).toBe("invalid_credentials");
    expect(error.message).toContain("invalid credentials");
    expect(rig.pins.confirmations[0]!.tb, "the engine accepted a wrong PIN").toBeNull();
    expectWiped(exchanges);
    session.close();
  });

  // --- A machine in the middle, with the right PIN --------------------------------------------

  it("aRelayingMachineInTheMiddleIsInvalidCredentials", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    // The app sees the machine's certificate; the engine sees the machine's client certificate.
    rig.pins.view = ENGINE_THROUGH_MITM;
    const session = await openUnauthenticated(rig);
    const error = await connectionError(claim(session, "123456", { certificates: APP_THROUGH_MITM, expected: MITM_SPKI }));
    expect(error.kind).toBe("invalid_credentials");
    expect(rig.pins.confirmations[0]!.tb, "the engine accepted a relayed exchange").toBeNull();
    expectWiped(exchanges);
    session.close();
  });

  it("aMachineInTheMiddleThatGuessesAWrongPinFailsTheEnginesConfirmation", async () => {
    const rig = await pinRig();
    // It plays the engine with a candidate PIN; without the right one it cannot make a Tb that checks.
    rig.pins.open("999999");
    rig.pins.view = APP_THROUGH_MITM;
    rig.pins.answer = "impostor";
    const session = await openUnauthenticated(rig);
    const error = await connectionError(claim(session, "123456", { certificates: APP_THROUGH_MITM, expected: MITM_SPKI }));
    expect(error.kind).toBe("pairing_not_verified");
    expectWiped(exchanges);
    session.close();
  });

  it("aConfirmationThatDoesNotMatchIsNotVerified", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    rig.pins.answer = "wrong_confirmation";
    const session = await openUnauthenticated(rig);
    expect((await connectionError(claim(session, "123456"))).kind).toBe("pairing_not_verified");
    expectWiped(exchanges);
    session.close();
  });

  it("anEngineCertificateThatIsNotTheOneOfTlsIsNotVerified", async () => {
    const rig = await pinRig();
    // The machine knows the PIN (it guessed right) and answers for the app's view of the connection, but hands over
    // the real engine's certificate to be pinned.
    rig.pins.open("123456");
    rig.pins.view = APP_THROUGH_MITM;
    rig.pins.answer = "other_certificate";
    rig.pins.otherCertificate = ENGINE_CERTIFICATE;
    const session = await openUnauthenticated(rig);
    const error = await connectionError(claim(session, "123456", { certificates: APP_THROUGH_MITM, expected: MITM_SPKI }));
    expect(error.kind).toBe("pairing_not_verified");
    expectWiped(exchanges);
    session.close();
  });

  it("anUnusableEngineShareIsNotVerifiedAndNotConfirmed", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    // A low-order share: the shared secret would be the neutral element whatever the PIN.
    rig.pins.answer = "low_order_share";
    const session = await openUnauthenticated(rig);
    expect((await connectionError(claim(session, "123456"))).kind).toBe("pairing_not_verified");
    await rig.transport.settle();
    expect(callsOf(rig, M.PairingPinConfirm), "no pairing.pin_confirm after an unusable share").toEqual([]);
    expectWiped(exchanges);
    session.close();
  });

  it("theNewErrorIsNotInvalidCredentials", () => {
    const error = ConnectionError.pairingNotVerified("x");
    expect(error.kind).not.toBe("invalid_credentials");
    expect(error.reconnect).toBe(false);
    expect(error.forgetsHost).toBe(false);
  });

  // --- The engine's other errors --------------------------------------------------------------------------

  async function exchangeFailing(prepare: (rig: Awaited<ReturnType<typeof pinRig>>) => void): Promise<ConnectionError> {
    const rig = await pinRig();
    prepare(rig);
    const session = await openUnauthenticated(rig);
    const failed = await connectionError(claim(session, "000000"));
    expect(callsOf(rig, M.PairingPinExchange)).toHaveLength(1);
    expectWiped(exchanges);
    session.close();
    return failed;
  }

  it("aClosedWindowIsPairingClosed", async () => {
    expect((await exchangeFailing(() => {})).kind).toBe("pairing_closed");
  });

  it("tooManyAttemptsKeepsTheRetryTime", async () => {
    const error = await exchangeFailing((rig) => {
      rig.pins.open();
      rig.pins.rateLimitedFor = 30_000;
    });
    expect(error.kind).toBe("too_many_attempts");
    expect(error.retryAfterMs).toBe(30_000);
  });

  it("anotherCodeIsARefusal", async () => {
    const error = await exchangeFailing((rig) => {
      rig.pins.open();
      rig.pins.methods[M.PairingPinExchange.name] = () => new FakeRpcError("internal", "boom");
    });
    expect(error.kind).toBe("pairing_refused");
    expect(error.code).toBe("internal");
  });

  it("aWindowClosedBeforeTheConfirmationIsPairingClosed", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    const confirm: FakeMethodHandler = rig.pins.methods[M.PairingPinConfirm.name]!;
    // Another window replaced it between the two calls.
    rig.pins.methods[M.PairingPinConfirm.name] = (params, ctx) => {
      ctx.engine.closePairing();
      return confirm(params, ctx);
    };
    const session = await openUnauthenticated(rig);
    expect((await connectionError(claim(session, "123456"))).kind).toBe("pairing_closed");
    expectWiped(exchanges);
    session.close();
  });

  // --- A cut or a cancellation halfway --------------------------------------------------------------------

  it("aConnectionLostDuringTheExchangeIsItsError", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    rig.pins.hold(M.PairingPinExchange.name);
    const session = await openUnauthenticated(rig);
    const outcome = connectionError(claim(session, "123456"));
    await rig.transport.settle();
    rig.engine.connection.drop();
    expect((await outcome).kind).toBe("connection_lost");
    expectWiped(exchanges);
  });

  it("aConnectionLostBeforeTheConfirmationsAnswerIsItsError", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    rig.pins.hold(M.PairingPinConfirm.name);
    const session = await openUnauthenticated(rig);
    const outcome = connectionError(claim(session, "123456"));
    await rig.transport.settle();
    expect(callsOf(rig, M.PairingPinConfirm)).toHaveLength(1);
    rig.engine.connection.drop();
    expect((await outcome).kind).toBe("connection_lost");
    expectWiped(exchanges);
  });

  it("aCancelledExchangeIsAbandoned", async () => {
    const rig = await pinRig();
    rig.pins.open("123456");
    rig.pins.hold(M.PairingPinConfirm.name);
    const session = await openUnauthenticated(rig);
    const outcome = connectionError(claim(session, "123456"));
    await rig.transport.settle();
    expect(callsOf(rig, M.PairingPinConfirm)).toHaveLength(1);
    // The app gives up (the dialog closes): the session ends while the confirmation is on its way.
    session.close();
    expect((await outcome).kind).toBe("connection_lost");
    expect(session.state.value.kind).toBe("closed");
    expectWiped(exchanges);
  });

  // --- No PIN nor secret in the logs ----------------------------------------------------------------------

  it("theLogsGetNeitherThePinNorTheExchangesSecrets", async () => {
    const pin = "482913";
    const logger = new RecordingLogger();

    // A pairing that works.
    const ok = await pinRig();
    ok.pins.open(pin);
    const session = await openUnauthenticated(ok);
    await claim(session, pin, { logger });
    session.close();

    // One a machine in the middle answers.
    const mitm = await pinRig();
    mitm.pins.open(pin);
    mitm.pins.view = APP_THROUGH_MITM;
    mitm.pins.answer = "other_certificate";
    mitm.pins.otherCertificate = ENGINE_CERTIFICATE;
    const session2 = await openUnauthenticated(mitm);
    expect((await connectionError(claim(session2, pin, { certificates: APP_THROUGH_MITM, expected: MITM_SPKI, logger }))).kind).toBe("pairing_not_verified");
    session2.close();

    // And a wrong PIN.
    const wrong = await pinRig();
    wrong.pins.open("111111");
    const session3 = await openUnauthenticated(wrong);
    expect((await connectionError(claim(session3, pin, { logger }))).kind).toBe("invalid_credentials");
    session3.close();

    const secrets = [ok, mitm, wrong].flatMap((rig) => [
      ...rig.pins.exchanges.map((x) => x.params.sid),
      ...rig.pins.confirmations.flatMap((c) => (c.tb === null ? [c.ta] : [c.ta, c.tb])),
    ]);
    expect(secrets.length).toBeGreaterThanOrEqual(6);
    const forms = secrets.flatMap((s) => {
      const hex = [...s].map((b) => b.toString(16).padStart(2, "0")).join("");
      const b64 = base64Encode(s);
      return [hex, hex.toUpperCase(), b64, b64.replace(/=+$/, "")];
    });
    expect(logger.lines.length, "nothing was logged").toBeGreaterThan(0);
    for (const line of logger.lines) {
      expect(line.includes(pin), `the PIN is in the log: ${line}`).toBe(false);
      for (const form of forms) expect(line.includes(form), `a secret of the exchange is in the log: ${line}`).toBe(false);
    }
    expect(logger.lines.some((l) => l.startsWith("pairing_failed"))).toBe(true);
    for (const x of exchanges) {
      expect(String(x)).not.toContain(pin);
      expect(JSON.stringify(x)).not.toContain(pin);
    }
  });
});
