import type { FeatureStore, StoredValue } from "@koe/shell";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TELEMETRY_SESSION_STARTED, TELEMETRY_USER_KEY, startTelemetry, telemetryTarget } from "../src/telemetry";

function memoryStore(): FeatureStore & { readonly values: Map<string, StoredValue> } {
  const values = new Map<string, StoredValue>();
  return { values, get: <T extends StoredValue>(key: string) => values.get(key) as T | undefined, set: (key, value) => void values.set(key, value), delete: (key) => void values.delete(key) };
}

const APP_ID = "11111111-2222-4333-8444-555555555555";

afterEach(() => vi.unstubAllGlobals());

describe("TelemetryDeck (the Apple apps' PublisherConfig)", () => {
  it("a build without the app id loads no SDK and sends nothing", async () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const loadSdk = vi.fn();
    for (const appID of [undefined, "", "   "]) {
      const store = memoryStore();
      expect(await startTelemetry({ appID, os: "linux", appVersion: "1.0.0", store, loadSdk })).toBe(false);
      expect(store.values.size).toBe(0);
    }
    expect(loadSdk).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
  });

  it("with an app id, the official SDK sends only the session's start, with the platform and version, and a hashed install id", async () => {
    const fetch = vi.fn(async () => new Response("{}"));
    vi.stubGlobal("fetch", fetch);
    const store = memoryStore();
    expect(await startTelemetry({ appID: ` ${APP_ID} `, os: "windows", appVersion: "1.2.3", store })).toBe(true);
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("https://nom.telemetrydeck.com/v2/");
    const [signal, ...more] = JSON.parse(String(init.body)) as { appID: string; type: string; clientUser: string; payload: Record<string, string> }[];
    expect(more).toEqual([]);
    expect(signal?.appID).toBe(APP_ID);
    expect(signal?.type).toBe(TELEMETRY_SESSION_STARTED);
    // The OS, and what tells the desktop app from the native Mac app, which shares its TelemetryDeck app.
    expect(signal?.payload).toEqual({
      "TelemetryDeck.Device.platform": "Windows",
      "TelemetryDeck.Device.operatingSystem": "Windows",
      "TelemetryDeck.AppInfo.version": "1.2.3",
      "KoeCode.client": "desktop",
    });
    // The install's id is random, kept, and never leaves as it is.
    const user = store.values.get(TELEMETRY_USER_KEY);
    expect(typeof user).toBe("string");
    expect(signal?.clientUser).not.toBe(user);
    expect(signal?.clientUser).toMatch(/^[0-9a-f]{64}$/);

    await startTelemetry({ appID: APP_ID, os: "macos", appVersion: "1.2.3", store });
    const again = JSON.parse(String((fetch.mock.calls[1] as unknown as [string, RequestInit])[1].body)) as { clientUser: string; payload: Record<string, string> }[];
    expect(again[0]?.clientUser).toBe(signal?.clientUser);
    expect(again[0]?.payload["TelemetryDeck.Device.platform"]).toBe("macOS");
  });

  it("with a namespace the signals go to its address, as the Swift SDK's Config.namespace; an invalid one is ignored", async () => {
    const fetch = vi.fn(async () => new Response("{}"));
    vi.stubGlobal("fetch", fetch);
    await startTelemetry({ appID: APP_ID, namespace: "ai.koecode", os: "linux", appVersion: "1.0.0", store: memoryStore() });
    expect((fetch.mock.calls[0] as unknown as [string])[0]).toBe("https://nom.telemetrydeck.com/v2/namespace/ai.koecode/");
    expect(telemetryTarget(undefined)).toBe("https://nom.telemetrydeck.com/v2/");
    expect(telemetryTarget("  ")).toBe("https://nom.telemetrydeck.com/v2/");
    expect(telemetryTarget("../x")).toBe("https://nom.telemetrydeck.com/v2/");
  });

  it("a network failure is ignored", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => Promise.reject(new TypeError("offline"))));
    await expect(startTelemetry({ appID: APP_ID, os: "linux", appVersion: "1.0.0", store: memoryStore() })).resolves.toBe(true);
  });
});
