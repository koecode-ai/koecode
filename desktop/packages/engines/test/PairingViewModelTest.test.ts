/*
 * Android's `feature/pairing/PairingViewModelTest.kt`, with its names, over a fake pairer. Of
 * `usedTokenAsksForANewQrAndScanAgainOpensTheCamera`, only asking for a new code is here (the desktop has no camera).
 * A link from outside the app is, on the desktop, a pasted one: it too is shown first.
 */
import { ConnectionError, type PairedEngine, pairedEngine, PairingLink, Spki } from "@koe/koewire-client";
import { describe, expect, it } from "vitest";
import { type Pairer, type PairingResult, type PairingStep, PairingViewModel, type PinSession } from "../src/index";

const fp = "ab".repeat(32);
const link = `koecode://pair?h=10.0.2.2,host.tail&p=8767&fp=${fp}&t=fake-token&n=Studio`;

function engine(name = "Studio"): PairedEngine {
  return pairedEngine({ id: "engine-studio", name, hosts: ["10.0.2.2"], port: 8767, spkiPin: fp, addedAt: 1 });
}

const paired = (name = "Studio"): PairingResult => ({ kind: "paired", engine: engine(name) });

/** Lets the promises the view model waits on settle. */
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

class FakePin implements PinSession {
  readonly host = "10.0.2.2";
  readonly port = 8767;
  readonly fingerprint = "ABAB ABAB ABAB ABAB";
  readonly engineName = "Mac Studio";
  readonly pins: string[] = [];
  closed = false;
  private readonly answers: (() => PairingResult)[];
  readonly alreadyPaired: boolean;

  constructor(answers: (() => PairingResult)[], alreadyPaired = false) {
    this.answers = answers;
    this.alreadyPaired = alreadyPaired;
  }

  async claim(pin: string): Promise<PairingResult> {
    this.pins.push(pin);
    const answer = this.answers.shift();
    if (answer === undefined) throw new Error("no answer");
    return answer();
  }

  close(): void {
    this.closed = true;
  }
}

class FakePairer implements Pairer {
  readonly links: PairingLink[] = [];
  linkAnswer: (link: PairingLink) => Promise<PairingResult> = () => Promise.reject(new Error("no link expected"));
  pinAnswer: (host: string, port: number) => Promise<PinSession> = () => Promise.reject(new Error("no PIN expected"));

  constructor(o: { linkAnswer?: FakePairer["linkAnswer"]; pinAnswer?: FakePairer["pinAnswer"] } = {}) {
    if (o.linkAnswer !== undefined) this.linkAnswer = o.linkAnswer;
    if (o.pinAnswer !== undefined) this.pinAnswer = o.pinAnswer;
  }

  preview(text: string) {
    const parsed = PairingLink.parse(text);
    return {
      link: parsed,
      name: parsed.name ?? parsed.hosts[0] ?? null,
      host: parsed.hosts[0] ?? null,
      port: parsed.port,
      remoteAccess: parsed.tailcat !== undefined,
      fingerprint: Spki.shortFingerprint(parsed.spkiSha256),
      known: null,
    };
  }

  pair(link: PairingLink): Promise<PairingResult> {
    this.links.push(link);
    return this.linkAnswer(link);
  }

  startPin(host: string, port: number): Promise<PinSession> {
    return this.pinAnswer(host, port);
  }
}

function viewModel(pairer: Pairer): PairingViewModel {
  return new PairingViewModel(pairer);
}

function as<K extends PairingStep["kind"]>(step: PairingStep, kind: K): Extract<PairingStep, { kind: K }> {
  expect(step.kind).toBe(kind);
  return step as Extract<PairingStep, { kind: K }>;
}

describe("PairingViewModelTest", () => {
  it("openedLinkPairsOnlyOnceTheUserConfirmsIt", async () => {
    // A link never pairs this computer by itself: who it pairs with first.
    const pairer = new FakePairer({ linkAnswer: async () => paired() });
    const vm = viewModel(pairer);

    vm.pasteLink(link);
    vm.pasteLink(link); // pasted again: still only shown
    const confirm = as(vm.step.value, "confirm_link");
    expect(confirm.host).toBe("10.0.2.2");
    expect(confirm.name).toBe("Studio");
    expect(confirm.fingerprint).toBe("ABAB ABAB ABAB ABAB");
    expect(pairer.links, "nothing is sent before the user says yes").toEqual([]);

    vm.confirmLink();
    await settle();
    expect(pairer.links).toHaveLength(1);
    expect(pairer.links[0]!.hosts).toEqual(["10.0.2.2", "host.tail"]);
    expect(pairer.links[0]!.port).toBe(8767);
    expect(vm.step.value).toEqual({ kind: "paired", name: "Studio", engineId: "engine-studio", known: false, own: false });
  });

  it("anOpenedLinkThatIsCancelledIsNeverPaired", async () => {
    const pairer = new FakePairer({ linkAnswer: async () => paired() });
    const vm = viewModel(pairer);
    vm.pasteLink(link);
    vm.reset();
    vm.confirmLink();
    await settle();
    expect(pairer.links).toEqual([]);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });

  it("linkUnderWayShowsItsName", async () => {
    let complete: (result: PairingResult) => void = () => {};
    const vm = viewModel(new FakePairer({ linkAnswer: () => new Promise((resolve) => (complete = resolve)) }));

    vm.pasteLink(link);
    vm.confirmLink();
    expect(vm.step.value).toEqual({ kind: "linking", name: "Studio" });

    complete(paired());
    await settle();
    expect(vm.step.value.kind).toBe("paired");
  });

  it("invalidLinkFailsWithoutDialling", () => {
    const pairer = new FakePairer();
    const vm = viewModel(pairer);

    vm.pasteLink("koecode://pair?h=10.0.2.2");

    const failed = as(vm.step.value, "failed");
    expect(failed.error).toEqual({ message: "pairing_error_invalid_link", action: "start_over" });
    expect(pairer.links).toEqual([]);
  });

  it("usedTokenAsksForANewQrAndScanAgainOpensTheCamera", async () => {
    // Only asking for a new code: the desktop has no camera, so a new link is pasted where the first one was.
    const vm = viewModel(new FakePairer({ linkAnswer: () => Promise.reject(ConnectionError.invalidCredentials("token used")) }));

    vm.pasteLink(link);
    vm.confirmLink();
    await settle();
    const failed = as(vm.step.value, "failed");
    expect(failed.error).toEqual({ message: "add_engine_error_invalid_token", action: "new_code" });

    vm.act(failed.error.action);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });

  it("unreachableLinkRetriesTheSameLink", async () => {
    let attempts = 0;
    const pairer = new FakePairer({
      linkAnswer: async () => {
        attempts++;
        if (attempts === 1) throw ConnectionError.unreachable("refused");
        return paired();
      },
    });
    const vm = viewModel(pairer);

    vm.pasteLink(link);
    vm.confirmLink();
    await settle();
    const failed = as(vm.step.value, "failed");
    expect(failed.error).toEqual({ message: "add_engine_error_unreachable", action: "retry" });

    vm.act("retry");
    await settle();
    expect(attempts).toBe(2);
    expect(pairer.links[1]).toBe(pairer.links[0]);
    expect(vm.step.value.kind).toBe("paired");
  });

  it("wrongServerForTheLinkSaysItIsNotTheEngine", async () => {
    const vm = viewModel(new FakePairer({ linkAnswer: () => Promise.reject(ConnectionError.pinRejected(null)) }));

    vm.pasteLink(link);
    vm.confirmLink();
    await settle();

    expect(as(vm.step.value, "failed").error.message).toBe("add_engine_error_not_the_engine");
  });

  it("pinShowsTheFingerprintThenPairs", async () => {
    const pin = new FakePin([() => paired()]);
    const hosts: string[] = [];
    const vm = viewModel(
      new FakePairer({
        pinAnswer: async (host, port) => {
          hosts.push(`${host}:${port}`);
          return pin;
        },
      }),
    );

    vm.connectForPin(" 10.0.2.2 ", 8767);
    expect(vm.step.value).toEqual({ kind: "connecting", host: "10.0.2.2", port: 8767 });
    await settle();
    expect(hosts).toEqual(["10.0.2.2:8767"]);
    const enter = as(vm.step.value, "enter_pin");
    expect(enter.fingerprint).toBe("ABAB ABAB ABAB ABAB");
    expect(enter.engineName).toBe("Mac Studio");

    vm.claim("123456");
    expect(as(vm.step.value, "enter_pin").claiming).toBe(true);
    await settle();
    expect(pin.pins).toEqual(["123456"]);
    expect(vm.step.value).toEqual({ kind: "paired", name: "Studio", engineId: "engine-studio", known: false, own: false });
  });

  it("wrongPinOnAnEngineAllowsAnotherTry", async () => {
    const pin = new FakePin([
      () => {
        throw ConnectionError.invalidCredentials("bad pin");
      },
      () => paired(),
    ]);
    const vm = viewModel(new FakePairer({ pinAnswer: async () => pin }));
    vm.connectForPin("10.0.2.2", 8767);
    await settle();

    vm.claim("000000");
    await settle();
    const again = as(vm.step.value, "enter_pin");
    expect(again.wrongPin).toBe(true);
    expect(again.claiming).toBe(false);
    expect(pin.closed).toBe(false);

    vm.claim("123456");
    await settle();
    expect(vm.step.value.kind).toBe("paired");
  });

  it("anEngineThePinCouldNotVerifyInvitesToTheQr", async () => {
    // The PIN exchange's confirmation or certificate did not check (maybe a machine in the middle): the link instead.
    const pin = new FakePin([
      () => {
        throw ConnectionError.pairingNotVerified("Tb does not match");
      },
    ]);
    const vm = viewModel(new FakePairer({ pinAnswer: async () => pin }));
    vm.connectForPin("10.0.2.2", 8767);
    await settle();

    vm.claim("123456");
    await settle();

    const failed = as(vm.step.value, "failed");
    expect(failed.error).toEqual({ message: "add_engine_error_not_verified", action: "use_link" });
    expect(pin.closed, "the pairing connection is not kept").toBe(true);
    vm.act(failed.error.action);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });

  it("alreadyPairedHostNeedsNoPin", async () => {
    const pin = new FakePin([() => paired()], true);
    const vm = viewModel(new FakePairer({ pinAnswer: async () => pin }));
    vm.connectForPin("10.0.2.2", 8767);
    await settle();
    expect(as(vm.step.value, "enter_pin").alreadyPaired).toBe(true);

    vm.claim("");
    await settle();
    expect(vm.step.value.kind).toBe("paired");
  });

  it("cancellingClosesTheOpenPairing", async () => {
    const pin = new FakePin([]);
    const vm = viewModel(new FakePairer({ pinAnswer: async () => pin }));
    vm.connectForPin("10.0.2.2", 8767);
    await settle();

    vm.reset();

    expect(pin.closed).toBe(true);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });

  it("badHostOrPortIsIgnored", () => {
    const vm = viewModel(new FakePairer());
    vm.connectForPin(" ", 8767);
    vm.connectForPin("10.0.2.2", 70000);
    vm.connectForPin("10.0.2.2", 0);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });
});

describe("the desktop's own cases", () => {
  it("a PIN pairing that opens after the user went back is closed", async () => {
    const pin = new FakePin([]);
    let open: (session: PinSession) => void = () => {};
    const vm = viewModel(new FakePairer({ pinAnswer: () => new Promise((resolve) => (open = resolve)) }));
    vm.connectForPin("10.0.2.2", 8767);
    vm.reset();
    open(pin);
    await settle();
    expect(pin.closed).toBe(true);
    expect(vm.step.value).toEqual({ kind: "choose" });
  });

  it("a closed window on the PIN asks for a new code and connects again without typing the address", async () => {
    const pins = [
      new FakePin([
        () => {
          throw ConnectionError.pairingClosed("window closed");
        },
      ]),
      new FakePin([() => paired()]),
    ];
    const hosts: string[] = [];
    const vm = viewModel(
      new FakePairer({
        pinAnswer: async (host, port) => {
          hosts.push(`${host}:${port}`);
          return pins[hosts.length - 1]!;
        },
      }),
    );
    vm.connectForPin("10.0.2.2", 8767);
    await settle();
    vm.claim("123456");
    await settle();
    const failed = as(vm.step.value, "failed");
    expect(failed.error).toEqual({ message: "add_engine_error_closed_pin", action: "new_code" });
    expect(pins[0]!.closed).toBe(true);

    vm.act("new_code");
    await settle();
    expect(hosts).toEqual(["10.0.2.2:8767", "10.0.2.2:8767"]);
    expect(as(vm.step.value, "enter_pin").wrongPin).toBe(false);
    vm.claim("654321");
    await settle();
    expect(vm.step.value.kind).toBe("paired");
  });

  it("the engine without this computer's certificate is not a wrong PIN", async () => {
    const pin = new FakePin([
      () => {
        throw ConnectionError.unpaired("bad PIN", "no_certificate");
      },
    ]);
    const vm = viewModel(new FakePairer({ pinAnswer: async () => pin }));
    vm.connectForPin("10.0.2.2", 8767);
    await settle();
    vm.claim("123456");
    await settle();
    expect(as(vm.step.value, "failed").error).toEqual({ message: "add_engine_error_no_client_certificate", action: "retry" });
  });

  it("an engine already in the list, or the own one, is said so", async () => {
    const own: PairingResult = { kind: "known", engine: { kind: "own", id: "own", name: "laptop" } };
    const known: PairingResult = { kind: "known", engine: engine("Studio") };
    const answers = [own, known];
    const vm = viewModel(new FakePairer({ linkAnswer: async () => answers.shift()! }));
    vm.pasteLink(link);
    vm.confirmLink();
    await settle();
    expect(vm.step.value).toMatchObject({ kind: "paired", known: true, own: true });
    vm.pasteLink(link);
    vm.confirmLink();
    await settle();
    expect(vm.step.value).toMatchObject({ kind: "paired", known: true, own: false, engineId: "engine-studio" });
  });
});
