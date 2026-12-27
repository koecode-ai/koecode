import type { App } from "./app";

/** The window's close button, for the page to ask before it closes: the system's (Tauri), or a test's double. */
export interface WindowClosing {
  /** While true, closing the window asks the page ({@link onRequest}) instead of quitting. */
  askBeforeClosing(enabled: boolean): Promise<void>;
  /** Hears each close that waits for the page. The function returned stops it. */
  onRequest(listener: () => void): () => void;
}

/**
 * Closing the window asks about the unsaved files when it would quit the app (with the tray it only hides). The core
 * is told as they come and go, and again on each request: without that answer it closes the window at the next one.
 */
export function installCloseQuestion(app: App, closing: WindowClosing): () => void {
  const { files } = app.unsaved;
  let told = false;
  const tell = () => {
    told = files.value.length > 0;
    closing.askBeforeClosing(told).catch((e: unknown) => app.log("close_question_not_set", { error: String(e) }));
  };
  tell();
  const stopFiles = files.subscribe((unsaved) => {
    if (unsaved.length > 0 !== told) tell();
  });
  const stopRequests = closing.onRequest(() => {
    tell();
    void app.requestClose();
  });
  return () => {
    stopRequests();
    stopFiles();
  };
}
