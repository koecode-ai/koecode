import { it, expect } from "vitest";
import { Backoff, reconnectPolicy } from "../../src/index";

it("caps consecutive failures and resets on success", () => {
  const backoff = new Backoff();
  expect(Array.from({ length: 8 }, () => backoff.next())).toEqual([500, 1000, 2000, 4000, 8000, 10000, 10000, 10000]);
  backoff.reset();
  expect(backoff.next()).toBe(500);
  expect(() => reconnectPolicy({ initialDelayMs: 0 })).toThrow(RangeError);
});
