import type { TransportKind } from "@koe/koewire-client";
import { type Role, rpcMethodByName } from "@koecode/koewire";
import type { MethodRef } from "./HostAction";

/** The system the app runs on (`@koe/platform` gives it; the tests inject it). */
export type DesktopOs = "linux" | "macos" | "windows";

/** The role an engine gives this app's connection (`x-auth`): one of the three a desktop app can get. */
export type ConnectionRole = Extract<Role, "desktop_app" | "cli" | "device">;

/**
 * The role of a connection, the only place that decides it (`welcome` does not carry it):
 * - the local socket on Linux and Windows → `desktop_app` (the engine gives it to the client that declares
 *   itself the desktop app, `DESKTOP_APP_HEADERS`; the engine's `platform.GrantsDesktopApp`);
 * - the local socket on macOS → `cli` (no macOS engine gives `desktop_app`: the Mac app is `mac_app`);
 * - TCP with mTLS → `device`, also through the own engine's forward (the same TLS, end to end).
 */
export function connectionRole(transport: TransportKind, os: DesktopOs): ConnectionRole {
  if (transport === "tcp" || transport === "forward") return "device";
  return os === "macos" ? "cli" : "desktop_app";
}

/**
 * The system this code runs on, for when nobody says ({@link DesktopOs}): Node's `process.platform` in
 * the tests, the WebView's user agent in the app. Linux when it cannot be told.
 */
export function hostOs(): DesktopOs {
  const scope = globalThis as { readonly process?: { readonly platform?: string }; readonly navigator?: { readonly userAgent?: string } };
  const platform = scope.process?.platform;
  if (platform === "darwin") return "macos";
  if (platform === "win32") return "windows";
  if (platform === "linux") return "linux";
  const agent = scope.navigator?.userAgent ?? "";
  if (/Mac OS X|Macintosh/.test(agent)) return "macos";
  if (/Windows/.test(agent)) return "windows";
  return "linux";
}

/**
 * Whether `role` may call `method` by the schema's `x-auth` (koewire's descriptor). A name the schema
 * does not have is not held back here: the engine answers it `unknown_method`.
 */
export function roleMayCall(role: ConnectionRole, method: MethodRef): boolean {
  const descriptor = typeof method === "string" ? rpcMethodByName(method) : method;
  return descriptor === undefined || descriptor.auth.includes(role);
}
