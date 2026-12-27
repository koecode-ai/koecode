/* The engine's calls over the app they answer for: not ready before it starts nor after it stops. */
import type { DeviceCall } from "@koe/koewire-client";
import { describe, expect, it } from "vitest";
import { APP_NOT_READY, type AppContext, AppDeviceMethods } from "../src/index";

const CALL = { engineId: "e", params: undefined } as unknown as DeviceCall;
const NOT_READY = { kind: "error", code: "unavailable", message: APP_NOT_READY };

describe("AppDeviceMethods", () => {
  it("answers for the app bound last, and stops only for its own", async () => {
    const methods = new AppDeviceMethods();
    const seen: AppContext[] = [];
    const { method, handle } = methods.handler("a.b", (app) => {
      seen.push(app);
      return { kind: "result", value: new Map() };
    });
    expect(method).toBe("a.b");
    expect(await handle(CALL)).toEqual(NOT_READY);
    const [first, second] = [{}, {}] as AppContext[];
    const stopFirst = methods.bind(first!);
    await handle(CALL);
    const stopSecond = methods.bind(second!);
    stopFirst();
    await handle(CALL);
    expect(seen[0]).toBe(first);
    expect(seen[1]).toBe(second);
    stopSecond();
    expect(await handle(CALL)).toEqual(NOT_READY);
  });
});
