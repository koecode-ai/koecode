/*
 * Checks over the desktop's own files, read in place:
 * - no text or source of the desktop writes a price: the plans and their prices are the service's, and Checkout shows
 *   them;
 * - the app never grants access from a subscription status: Pro is the service's answer and its proof, never Stripe's status names.
 * Each search is first proved on a planted sample, so that a search that finds nothing is known to be able to.
 */
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";

const DESKTOP = resolve(import.meta.dirname, "../../..");

/** The desktop's own texts and interface sources: every package's and the app's `src` and `texts`. */
function desktopFiles(): string[] {
  const roots = [join(DESKTOP, "app")];
  for (const name of readdirSync(join(DESKTOP, "packages"))) roots.push(join(DESKTOP, "packages", name));
  const out: string[] = [];
  const walk = (dir: string): void => {
    let names: string[];
    try {
      names = readdirSync(dir);
    } catch {
      return;
    }
    for (const name of names) {
      const path = join(dir, name);
      if (statSync(path).isDirectory()) {
        if (name !== "node_modules") walk(path);
      } else if (/\.(tsx?|json)$/.test(name) && !/\.(test|spec)\.tsx?$/.test(name)) out.push(path);
    }
  };
  for (const root of roots) for (const part of ["src", "texts"]) walk(join(root, part));
  return out;
}

/** An amount with a currency, or an amount per period: «3,99 €», «€34.99», «$4», «4.99/month», «34,99 al año». */
const PRICE = /(\d+(?:[.,]\d{1,2})?\s?(?:€|\$|£|EUR|USD)(?![A-Za-z]))|((?:€|\$|£)\s?\d)|(\d(?:[.,]\d{1,2})?\s?(?:\/|al|a la|per|a)\s?(?:mes|año|month|year|yr|mo)\b)/i;

/**
 * In code, where `$` is a template's or a regex's: a euro or pound sign, or a currency code, next to an amount or a
 * value put in (check-texts already keeps every visible text out of the code, in the texts).
 */
const PRICE_IN_CODE = /(\d|\})\s?(€|£|\bEUR\b|\bUSD\b)|(€|£|\bEUR\b|\bUSD\b)\s?(\d|\$\{)|\b(unit_amount|price|amount)\s*[:=]\s*\d/i;

/** Stripe's subscription statuses, as strings in code. */
const STATUS = /["'`](trialing|past_due|incomplete_expired|incomplete|unpaid|canceled|paused)["'`]/;

function hits(pattern: RegExp, files: readonly string[]): string[] {
  const found: string[] = [];
  for (const file of files) {
    const text = readFileSync(file, "utf8");
    text.split("\n").forEach((line, i) => {
      if (pattern.test(line)) found.push(`${relative(DESKTOP, file)}:${i + 1}: ${line.trim()}`);
    });
  }
  return found;
}

describe("no amount is written", () => {
  it("finds a planted price in every form it looks for", () => {
    for (const planted of ["Pro: 3,99 €", "€34.99 a year", "$4 / month", "34,99 al año", "3.99/mo", "4 EUR"]) expect(PRICE.test(planted), planted).toBe(true);
    for (const fine of ["Version 0.4.0", "port 8765", "12 hours", "5 apps"]) expect(PRICE.test(fine), fine).toBe(false);
    for (const planted of ["`${amount} €`", "`4 €`", "price: 399", "unit_amount = 399", "`EUR ${value}`"]) expect(PRICE_IN_CODE.test(planted), planted).toBe(true);
    for (const fine of ['out.replace(LINK, "$1")', "`${running}\\u0000${bundle}`", "viewBox={`0 0 ${size} ${size}`}"]) expect(PRICE_IN_CODE.test(fine), fine).toBe(false);
  });

  it("finds none in the desktop's texts and sources", () => {
    const files = desktopFiles();
    expect(files.length).toBeGreaterThan(100);
    expect(hits(PRICE, files.filter((file) => file.endsWith(".json")))).toEqual([]);
    expect(hits(PRICE_IN_CODE, files.filter((file) => !file.endsWith(".json")))).toEqual([]);
  });
});

describe("no subscription status determines access", () => {
  it("finds a planted status", () => {
    expect(STATUS.test('if (status === "trialing")')).toBe(true);
    expect(STATUS.test("state === 'past_due'")).toBe(true);
  });

  it("finds none outside the display of the subscription", () => {
    const account = desktopFiles().filter((file) => !file.endsWith("AccountSection.tsx") && file.includes(`${join("packages", "account")}/`));
    expect(account.length).toBeGreaterThan(5);
    expect(hits(STATUS, account)).toEqual([]);
  });
});
