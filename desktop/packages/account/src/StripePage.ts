/*
 * Opening Stripe's pages: the app opens only a URL from the service that is
 * `https`, with no user or password, on port 443 or none, whose host is exactly Stripe Checkout's (for checkout) or
 * the customer portal's (for the portal). Anything else is refused and never opened. And after opening checkout, how
 * often the app asks for the account until Pro arrives or the session expires.
 */

export type StripePageKind = "checkout" | "portal";

const HOSTS: Readonly<Record<StripePageKind, string>> = { checkout: "checkout.stripe.com", portal: "billing.stripe.com" };

/** Whether `url` may be opened as Stripe's `kind` page. */
export function isStripePage(url: string, kind: StripePageKind): boolean {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return false;
  }
  if (parsed.protocol !== "https:" || parsed.username !== "" || parsed.password !== "") return false;
  if (parsed.port !== "" && parsed.port !== "443") return false;
  // The host as written, not only as parsed: no trailing dot, no other spelling.
  const written = /^https:\/\/([^/?#]*)/i.exec(url)?.[1]?.replace(/:443$/, "");
  return parsed.hostname === HOSTS[kind] && written === HOSTS[kind];
}

/**
 * The waits between the account calls after a checkout opened, in seconds: they grow from 5 s to 2 minutes, so that a
 * payment made at once shows at once and a long session stays far within the service's 120 calls an hour for the
 * installation.
 */
export function checkoutWait(attempt: number): number {
  return Math.min(120, 5 * 2 ** Math.max(0, attempt));
}
