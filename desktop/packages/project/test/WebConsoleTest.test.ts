/**
 * Android's `WebConsoleTest` (android/app/src/test/kotlin/ai/koecode/android/web/WebConsoleTest.kt), every case with
 * its name: the console buffer and its filter, as the iPhone's `WebViewBufferFiltering`.
 *
 * Deviations, all from reading being asynchronous here (the pattern runs in a worker, which is stopped when time is
 * up; Android times the regex by reading the text char by char):
 * - `read` returns a promise; the cases await it.
 * - The workers are Node's (`node:worker_threads`) running the same source as the window's (PATTERN_WORKER_SOURCE).
 * - Two cases of our own at the end: entries added while a pattern runs survive `clear`, and a page's stray limit.
 */
import { Worker } from "node:worker_threads";
import { describe, expect, it } from "vitest";
import { type ConsoleEntry, type PatternWorker, PatternTooSlow, WebConsole, workerPatternMatcher } from "../src";

function nodeWorker(source: string): PatternWorker {
  const worker = new Worker(source, { eval: true });
  const adapter: PatternWorker = {
    postMessage: (data) => worker.postMessage(data),
    onmessage: null,
    onerror: null,
    terminate: () => void worker.terminate(),
  };
  worker.on("message", (data) => adapter.onmessage?.(data));
  worker.on("error", (error) => adapter.onerror?.(error));
  return adapter;
}

const matcher = workerPatternMatcher(nodeWorker);

describe("WebConsoleTest", () => {
  const newConsole = (capacity?: number) => new WebConsole(capacity ?? WebConsole.MAX_ENTRIES, matcher);

  const setUp = () => {
    const console = newConsole();
    const add = (level: string, message: string, at = 0) => console.add({ level, message, timestamp: at });
    const messages = async (
      options: { level?: string; pattern?: string; limit?: number; clear?: boolean } = {},
      from: WebConsole = console,
    ) => (await from.read(options)).map((entry: ConsoleEntry) => entry.message);
    return { console, add, messages };
  };

  it("keepsTheNewestThousandOldestFirst", async () => {
    const { console, add } = setUp();
    for (let i = 0; i < 1_005; i++) add("log", `m${i}`, i);
    expect(console.size).toBe(1_000);
    const all = await console.read({ limit: 2_000 });
    expect(all[0]!.message).toBe("m5");
    expect(all[all.length - 1]!.message).toBe("m1004");
    expect(all[0]!.timestamp).toBe(5);
  });

  it("aSmallerBufferKeepsItsCapacity", async () => {
    const { messages } = setUp();
    const small = newConsole(2);
    for (const m of ["a", "b", "c"]) small.add({ level: "log", message: m, timestamp: 0 });
    expect(await messages({}, small)).toEqual(["b", "c"]);
  });

  it("theLimitIsTwoHundredOfTheNewest", async () => {
    const { add, messages } = setUp();
    for (let i = 0; i < 250; i++) add("log", `m${i}`);
    const read = await messages();
    expect(read).toHaveLength(200);
    expect(read[0]).toBe("m50");
    expect(await messages({ limit: 2 })).toEqual(["m248", "m249"]);
    expect(await messages({ limit: 0 })).toEqual([]);
    expect(await messages({ limit: -3 })).toEqual([]);
  });

  it("filtersByLevel", async () => {
    const { add, messages } = setUp();
    add("log", "a");
    add("error", "b");
    add("warn", "c");
    add("error", "d");
    expect(await messages({ level: "error" })).toEqual(["b", "d"]);
    expect(await messages({ level: "" })).toEqual([]);
  });

  it("filtersByARegexAnywhereInTheMessage", async () => {
    const { add, messages } = setUp();
    add("log", "GET /api/users 200");
    add("log", "GET /api/tasks 500");
    add("error", "TypeError: x is undefined");
    expect(await messages({ pattern: "5\\d\\d$" })).toEqual(["GET /api/tasks 500"]);
    expect(await messages({ pattern: "Error" })).toEqual(["TypeError: x is undefined"]);
    expect(await messages({ pattern: "" })).toHaveLength(3);
  });

  it("anInvalidRegexIsIgnored", async () => {
    const { add, messages } = setUp();
    add("log", "a");
    add("log", "b");
    expect(await messages({ pattern: "(unclosed" })).toEqual(["a", "b"]);
  });

  it("levelPatternAndLimitTogether", async () => {
    const { add, messages } = setUp();
    add("error", "fail 1");
    add("log", "fail 2");
    add("error", "ok");
    add("error", "fail 3");
    add("error", "fail 4");
    expect(await messages({ level: "error", pattern: "fail", limit: 2 })).toEqual(["fail 3", "fail 4"]);
  });

  it("clearEmptiesAllOfItAfterReading", async () => {
    const { console, add, messages } = setUp();
    add("log", "a");
    add("error", "b");
    expect(await messages({ level: "error", clear: true })).toEqual(["b"]);
    expect(console.size).toBe(0);
    expect(await messages()).toEqual([]);
  });

  it("aPatternThatBacktracksWithoutEndGivesUp", async () => {
    const { console, add, messages } = setUp();
    add("log", `${"a".repeat(64)}!`);
    const started = performance.now();
    const failure = await console.read({ pattern: "(.*a){20}$", clear: true }).then(
      () => null,
      (error: unknown) => error,
    );
    expect(performance.now() - started, "gave up in time").toBeLessThan(3_000);
    expect(failure).toBeInstanceOf(PatternTooSlow);
    expect(console.size, "the buffer left as it was").toBe(1);
    expect(await messages({ pattern: "!$" })).toEqual([`${"a".repeat(64)}!`]);
  });

  it("aHugeMessageIsCut", async () => {
    const { console, add } = setUp();
    add("log", "x".repeat(1_000_000));
    const [kept] = await console.read();
    expect(kept!.message.length).toBeLessThanOrEqual(WebConsole.MAX_MESSAGE_CHARS + 1);
    expect(kept!.message.endsWith("…")).toBe(true);
    add("log", "short");
    const all = await console.read();
    expect(all[all.length - 1]!.message).toBe("short");
  });

  // Our own: reading is asynchronous here.

  it("whatArrivesWhileAPatternRunsIsNotCleared", async () => {
    const { console, add, messages } = setUp();
    add("log", "old");
    const reading = console.read({ pattern: "o", clear: true });
    add("log", "new");
    expect((await reading).map((entry) => entry.message)).toEqual(["old"]);
    expect(await messages()).toEqual(["new"]);
  });

  it("aLimitThatIsNotANumberIsTheDefault", async () => {
    const { add, messages } = setUp();
    for (let i = 0; i < 250; i++) add("log", `m${i}`);
    expect(await messages({ limit: Number.NaN })).toHaveLength(WebConsole.DEFAULT_LIMIT);
    expect(await messages({ limit: 2.7 })).toEqual(["m248", "m249"]);
  });
});
