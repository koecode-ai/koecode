/** Each screenshot starts a fresh appsim so both themes see the same account. */
import type { BrowserContext } from "playwright";
import { startBillingLocal } from "../packages/account/real/billingLocalProcess.ts";

/** app/screens/account.ts's `BILLING_ORIGIN` (the runner is plain Node and does not import the page's modules). */
export const BILLING_ORIGIN = "http://appsim.invalid";

/** The request headers that go on to appsim: the body's type and the signature's. */
const FORWARDED = /^(content-type|koecode-[a-z-]+)$/i;

const CORS = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Methods": "POST",
  "Access-Control-Allow-Headers": "Content-Type, KoeCode-Identity, KoeCode-Timestamp, KoeCode-Nonce, KoeCode-Signature",
  "Access-Control-Expose-Headers": "Retry-After",
};

/** Starts appsim for the pages of `context`; what it returns stops it. */
export async function attachBillingLocal(context: BrowserContext): Promise<() => Promise<void>> {
  const billing = await startBillingLocal();
  await context.addInitScript((facts) => {
    (window as unknown as { koeBillingLocal: unknown }).koeBillingLocal = facts;
  }, { audience: billing.audience, keys: billing.keys });
  await context.route(`${BILLING_ORIGIN}/**`, async (route) => {
    const request = route.request();
    if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: CORS });
    const headers = Object.fromEntries(Object.entries(request.headers()).filter(([name]) => FORWARDED.test(name)));
    const body = request.postDataBuffer();
    const response = await fetch(`${billing.baseUrl}${new URL(request.url()).pathname}`, { method: request.method(), headers, ...(body === null ? {} : { body }) });
    const retry = response.headers.get("Retry-After");
    return route.fulfill({
      status: response.status,
      headers: { ...CORS, "Content-Type": response.headers.get("Content-Type") ?? "application/json", ...(retry === null ? {} : { "Retry-After": retry }) },
      body: Buffer.from(await response.arrayBuffer()),
    });
  });
  return () => billing.stop();
}

/** The screens of a run: with `--account` and no names, the account's (`account-…`); billing ones only with it. */
export function accountSelection(all: readonly string[], billing: readonly string[], requested: readonly string[], account: boolean): { screens: string[]; skipped: string[] } {
  const named = requested.length === 0 && account ? all.filter((name) => name.startsWith("account-")) : null;
  const chosen = named ?? all.filter((name) => requested.length === 0 || requested.includes(name));
  if (account) return { screens: chosen, skipped: [] };
  return { screens: chosen.filter((name) => !billing.includes(name)), skipped: chosen.filter((name) => billing.includes(name)) };
}
