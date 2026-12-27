// The design tokens, then the base look of the controls, before any other import: base.css declares the order of
// the style layers, so it must be the first stylesheet the page meets, ahead of every feature sheet.
import "@koe/shell/theme/tokens.css";
import "@koe/shell/theme/base.css";
import { TauriTransport } from "@koe/koewire-client";
import { TauriNotificationSystem, TauriTray, TauriWindowClosing, exitApp } from "@koe/platform";
import { AppProvider, TauriEngineSupervisor, Window } from "@koe/shell";
import "@koe/shell/styles.css";
import { getVersion } from "@tauri-apps/api/app";
import { DISTRIBUTION_FEATURE_ID } from "@koe/distribution";
import { corePageWebViews } from "@koe/project";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { bootApp } from "./boot";
import { installDevTools } from "./devTools";
import { features } from "./features";

async function main(): Promise<void> {
  const root = document.getElementById("root");
  if (root === null) return;
  const appVersion = await getVersion().catch(() => "0.0.0");
  // What the core's page webview can do decides what the app announces, before any connection.
  const page = await corePageWebViews()
    .capabilities()
    .catch(() => ({ screenshot: false }));
  const booted = await bootApp(features(page), {
    transport: new TauriTransport(),
    supervisor: new TauriEngineSupervisor(),
    notifications: new TauriNotificationSystem(),
    tray: new TauriTray(),
    closing: new TauriWindowClosing(),
    exit: () => exitApp(),
    appVersion,
  });
  // A page that reloads (development) leaves no connection or feature behind: the core closes its connections too.
  window.addEventListener("pagehide", () => booted.stop());
  if (import.meta.env.DEV) installDevTools(booted.app);
  // TelemetryDeck only in a build with the publisher's app id; without one this is left out of the build.
  if (__KOECODE_TELEMETRYDECK_APP_ID__ !== "") {
    void import("@koe/distribution/telemetry").then(({ startTelemetry }) =>
      startTelemetry({
        appID: __KOECODE_TELEMETRYDECK_APP_ID__,
        namespace: __KOECODE_TELEMETRYDECK_NAMESPACE__,
        os: booted.app.windowChrome.os,
        appVersion,
        store: booted.app.context.store(DISTRIBUTION_FEATURE_ID),
        testMode: import.meta.env.DEV,
      }),
    );
  }
  createRoot(root).render(
    <StrictMode>
      <AppProvider app={booted.app}>
        <Window />
      </AppProvider>
    </StrictMode>,
  );
}

void main();
