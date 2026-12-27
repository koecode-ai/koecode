// The address, the code, the key and the proof never reach a log.
// Signs in against appsim through the app's holder and logger, then searches everything it logged; the
// account record, which holds the address and the proof, goes only to the core (the system's secret store).
import { afterAll, beforeAll, expect, it } from "vitest";
import { Account } from "../src/Account";
import { type BillingLocal, NodeCore, startBillingLocal } from "./billingLocal";

let billing: BillingLocal;

beforeAll(async () => {
  billing = await startBillingLocal();
});

afterAll(async () => {
  await billing?.stop();
});

it("logs no address, code, key or proof while signing in, failing, buying and signing out", async () => {
  const email = `private-${process.pid}@example.com`;
  await billing.buy(email);
  const core = new NodeCore(billing);
  const logged: string[] = [];
  const account = new Account({
    core,
    label: "Test computer",
    locale: () => "es",
    openUrl: () => Promise.resolve(),
    logger: (event, fields) => logged.push(JSON.stringify([event, fields ?? {}])),
  });
  await account.load();
  await account.startSignIn(email);
  await account.finishSignIn("000000");
  await account.askCodeAgain();
  const code = await billing.lastCode(email);
  await account.finishSignIn(code);
  expect(account.view.value.state).toBe("pro");
  await account.manage();
  await account.refresh();
  core.baseUrl = "http://127.0.0.1:9";
  await account.refresh();
  core.baseUrl = billing.baseUrl;
  await account.signOut();

  const record = JSON.parse(core.written.find((r) => r.includes('"proof":"')) ?? "{}") as { proof?: string };
  const proof = JSON.parse(record.proof ?? "{}") as { payload?: string; sig?: string };
  const key = core.key.privateKey.export({ type: "pkcs8", format: "der" }).toString("base64");
  const spki = core.key.publicKey.export({ type: "spki", format: "der" }).toString("base64");
  const secrets = [email, email.split("@")[0] as string, code, proof.payload, proof.sig, key, spki];
  expect(secrets.every((s) => typeof s === "string" && s.length > 0)).toBe(true);
  expect(logged.length).toBeGreaterThan(0);
  for (const line of logged) for (const secret of secrets) expect(line.includes(secret as string), `${line} holds a secret`).toBe(false);
});
