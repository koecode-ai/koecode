import type { App } from "@koe/shell";

/** What `npm run dev` puts in the page's console as `window.koeDev`. */
export interface DevTools {
  /** Shows a test notification of the selected session: clicking it brings the window and that session back. */
  notify(): string;
}

/** Development only (`import.meta.env.DEV`): a few commands to try the app by hand from the console. */
export function installDevTools(app: App): DevTools {
  const tools: DevTools = {
    notify() {
      const ref = app.navigation.state.value.selected;
      if (ref === null) return "select a session first";
      const name = app.client.state.value.session(ref)?.name ?? ref.sessionId;
      const id = `dev-${Date.now()}`;
      app.context.notifications.show({ id, title: name, body: app.texts.t("test_notification"), target: { kind: "session", ref } });
      return id;
    },
  };
  (window as unknown as { koeDev: DevTools }).koeDev = tools;
  return tools;
}
