/*
 * TelemetryDeck, as the Apple apps have it (apple/Shared/Services/PublisherConfig.swift): only when the build carries
 * the publisher's app id (KOECODE_TELEMETRYDECK_APP_ID_DESKTOP, the Mac app's), and then only
 * what the Apple SDK sends by itself: the session's start, with the platform, the operating system and the app's
 * version, plus `KoeCode.client: desktop`, which tells this app from the native Mac app in the same TelemetryDeck
 * app. No custom signals and no personal data: the user is a random id of this install, hashed by the SDK before it
 * leaves. Without an app id the SDK is not even loaded, and nothing goes to the network.
 */
import type { FeatureStore } from "@koe/shell";
import type { DesktopOs } from "@koe/state";

/** The signal the Apple SDK sends when a session starts. */
export const TELEMETRY_SESSION_STARTED = "TelemetryDeck.Session.started";

/** Where this install's random user id is kept, in the distribution feature's store. */
export const TELEMETRY_USER_KEY = "telemetryUser";

/** Which KoeCode app sent a signal: the desktop app shares the native Mac app's TelemetryDeck app. */
export const TELEMETRY_CLIENT_KEY = "KoeCode.client";
export const TELEMETRY_CLIENT = "desktop";

/** TelemetryDeck's ingest address, and the one of a namespace (as the Swift SDK's `Config.namespace`). */
const INGEST = "https://nom.telemetrydeck.com/v2/";
const NAMESPACE = /^[a-z0-9][a-z0-9.-]*$/i;

/** The platform's name, as TelemetryDeck's Apple SDK names its own. */
const PLATFORM_NAMES: Readonly<Record<DesktopOs, string>> = { macos: "macOS", windows: "Windows", linux: "Linux" };

/** What the app needs of `@telemetrydeck/sdk`. */
export interface TelemetryClient {
  signal(type: string, payload?: Record<string, string>): Promise<unknown>;
}
export type TelemetrySdk = new (options: { appID: string; clientUser: string; target: string; testMode?: boolean }) => TelemetryClient;

export interface TelemetryOptions {
  /** The build's app id: empty or missing, no telemetry. */
  readonly appID: string | undefined;
  /** The build's TelemetryDeck namespace (`ai.koecode`); empty or missing, none. */
  readonly namespace?: string | undefined;
  readonly os: DesktopOs;
  readonly appVersion: string;
  /** Keeps this install's random user id. */
  readonly store: FeatureStore;
  /** A development build: its signals are test signals, as the Apple SDK's in Debug. */
  readonly testMode?: boolean;
  /** Loads the SDK; the official one unless a test gives another. */
  readonly loadSdk?: () => Promise<TelemetrySdk>;
}

/** The trimmed app id, or null for none. */
export function telemetryAppId(raw: string | undefined): string | null {
  const id = raw?.trim() ?? "";
  return id === "" ? null : id;
}

/** Where the signals go: the namespace's address with a valid namespace, else the plain one. */
export function telemetryTarget(namespace: string | undefined): string {
  const name = namespace?.trim() ?? "";
  return NAMESPACE.test(name) ? `${INGEST}namespace/${name}/` : INGEST;
}

/** This install's random user id: made once and kept. */
function installUser(store: FeatureStore): string {
  const kept = store.get<string>(TELEMETRY_USER_KEY);
  if (typeof kept === "string" && kept !== "") return kept;
  const made = crypto.randomUUID();
  store.set(TELEMETRY_USER_KEY, made);
  return made;
}

/** Sends the session's start when the build has an app id; says whether it did. A network failure is ignored. */
export async function startTelemetry(o: TelemetryOptions): Promise<boolean> {
  const appID = telemetryAppId(o.appID);
  if (appID === null) return false;
  const Sdk = await (o.loadSdk ?? loadOfficialSdk)();
  const client = new Sdk({ appID, clientUser: installUser(o.store), target: telemetryTarget(o.namespace), testMode: o.testMode === true });
  const platform = PLATFORM_NAMES[o.os];
  await client
    .signal(TELEMETRY_SESSION_STARTED, {
      "TelemetryDeck.Device.platform": platform,
      "TelemetryDeck.Device.operatingSystem": platform,
      "TelemetryDeck.AppInfo.version": o.appVersion,
      [TELEMETRY_CLIENT_KEY]: TELEMETRY_CLIENT,
    })
    .catch(() => undefined);
  return true;
}

async function loadOfficialSdk(): Promise<TelemetrySdk> {
  const module = await import("@telemetrydeck/sdk");
  return module.default as unknown as TelemetrySdk;
}
