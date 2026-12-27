import type { AppContext } from "@koe/shell";

export type OpeningView = "chat" | "terminal";

const KEY = "opening_view";

/** The device default sent on session.open_view, before a choice in the session itself. */
export function openingView(app: AppContext): OpeningView {
  return app.store("sessions").get(KEY) === "chat" ? "chat" : "terminal";
}

export function setOpeningView(app: AppContext, view: OpeningView): void {
  app.store("sessions").set(KEY, view);
}
