// Which of the service's URLs the app opens, and how often it asks for
// the account while a payment is awaited.
import { describe, expect, it } from "vitest";
import { checkoutWait, isStripePage } from "../src/StripePage";

describe("Stripe's pages", () => {
  it.each([
    ["https://checkout.stripe.com/c/pay/cs_test_a1", "checkout", true],
    ["https://checkout.stripe.com:443/c/pay/cs_test_a1", "checkout", true],
    ["https://billing.stripe.com/p/session/test_1", "portal", true],
    ["https://billing.stripe.com/p/session/test_1", "checkout", false],
    ["https://checkout.stripe.com/c/pay/cs_test_a1", "portal", false],
    ["http://checkout.stripe.com/c/pay/cs_test_a1", "checkout", false],
    ["https://checkout.stripe.com:8443/c/pay/cs_test_a1", "checkout", false],
    ["https://user:pass@checkout.stripe.com/c/pay/cs_test_a1", "checkout", false],
    ["https://user@checkout.stripe.com/c/pay/cs_test_a1", "checkout", false],
    ["https://checkout.stripe.com.evil.example/c/pay", "checkout", false],
    ["https://evil.example/checkout.stripe.com", "checkout", false],
    ["https://checkout.stripe.com./c/pay/cs_test_a1", "checkout", false],
    ["https://CHECKOUT.stripe.com/c/pay/cs_test_a1", "checkout", false],
    ["https://stripe.com/c/pay", "checkout", false],
    ["javascript:alert(1)", "checkout", false],
    ["not a url", "portal", false],
  ] as const)("%s as %s: %s", (url, kind, opens) => {
    expect(isStripePage(url, kind)).toBe(opens);
  });
});

describe("waiting for a payment", () => {
  it("asks soon, then less and less often, never less than every two minutes", () => {
    const waits = Array.from({ length: 12 }, (_, attempt) => checkoutWait(attempt));
    expect(waits.slice(0, 6)).toEqual([5, 10, 20, 40, 80, 120]);
    expect(waits.every((w, i) => i === 0 || w >= (waits[i - 1] ?? 0))).toBe(true);
    expect(Math.max(...waits)).toBe(120);
    // An hour of waiting stays far within the service's 120 calls an hour for the installation.
    let elapsed = 0;
    let calls = 0;
    while (elapsed < 3600) elapsed += checkoutWait(calls++);
    expect(calls).toBeLessThan(40);
  });
});
