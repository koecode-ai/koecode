/**
 * The publisher's TelemetryDeck app of a build: the environment's, else desktop/.env.local's (git-ignored). The
 * window's build takes it from here (app/vite.config.ts), and so does the check of a package to give out:
 *
 *     node scripts/telemetry-app.ts
 *
 * Exit code 1 when there is no app id. It never prints the values.
 */
import { basename, resolve } from "node:path";
import { loadEnv } from "vite";

const PREFIX = "KOECODE_TELEMETRYDECK_";
const APP_ID = `${PREFIX}APP_ID_DESKTOP`;

/** The app id and the namespace, empty when they are not set. */
export function telemetryApp(desktop: string, env: NodeJS.ProcessEnv = process.env): { appId: string; namespace: string } {
  const local = loadEnv("production", desktop, PREFIX);
  const value = (key: string): string => (env[key] ?? local[key] ?? "").trim();
  return { appId: value(APP_ID), namespace: value(`${PREFIX}NAMESPACE`) };
}

if (process.argv[1] !== undefined && basename(process.argv[1]) === "telemetry-app.ts") {
  if (telemetryApp(resolve(import.meta.dirname, "..")).appId === "") {
    console.error(`telemetry-app: no TelemetryDeck app id: set ${APP_ID} in the environment or in desktop/.env.local`);
    process.exitCode = 1;
  }
}
