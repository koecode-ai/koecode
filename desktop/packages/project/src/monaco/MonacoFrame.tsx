import { useFrameContextMenuGuard } from "@koe/shell";
import { useEffect, useRef, useState } from "react";
import { type MonacoConfig, MonacoBridge, type MonacoEvents, iframeFrame } from "./MonacoBridge";
import { type MonacoPage, monacoPageUrl } from "./monacoPages";

const DARK_QUERY = "(prefers-color-scheme: dark)";

/**
 * The Mac's theme of the editor for the window's colour scheme: the app's Appearance when it forces one (the page's
 * `data-theme`, set with its `color-scheme`), else the system's.
 */
export function monacoTheme(root: HTMLElement | undefined = globalThis.document?.documentElement): string {
  const forced = root?.dataset["theme"];
  if (forced === "dark") return "vs-dark";
  if (forced === "light") return "vs";
  return typeof window.matchMedia === "function" && window.matchMedia(DARK_QUERY).matches ? "vs-dark" : "vs";
}

/**
 * Calls `onChange` with the editor's theme each time it changes while the app runs: the Appearance setting or the
 * system's scheme. Returns the function that stops watching.
 */
export function watchMonacoTheme(onChange: (theme: string) => void, root: HTMLElement | undefined = globalThis.document?.documentElement): () => void {
  let current = monacoTheme(root);
  const check = () => {
    const next = monacoTheme(root);
    if (next === current) return;
    current = next;
    onChange(next);
  };
  const media = typeof window.matchMedia === "function" ? window.matchMedia(DARK_QUERY) : undefined;
  media?.addEventListener?.("change", check);
  const observer = root !== undefined && typeof MutationObserver === "function" ? new MutationObserver(check) : undefined;
  if (root !== undefined) observer?.observe(root, { attributes: true, attributeFilter: ["data-theme", "style"] });
  return () => {
    media?.removeEventListener?.("change", check);
    observer?.disconnect();
  };
}

export interface MonacoFrameProps {
  page: MonacoPage;
  /** `initEditor`'s configuration, read when the page loads. */
  config?: MonacoConfig;
  /** What the page tells; the latest ones are used, so they may change on every render. */
  events?: MonacoEvents;
  /** The bridge of this frame, once mounted (and `undefined` when it goes): the editor's and the diff's calls. */
  onBridge?(bridge: MonacoBridge | undefined): void;
  className?: string;
}

/**
 * One of the Mac's Monaco pages in a same-origin iframe, with its {@link MonacoBridge}: the files' editor
 * and the git diff are built on it.
 */
export function MonacoFrame({ page, config, events, onBridge, className }: MonacoFrameProps) {
  const guardFrame = useFrameContextMenuGuard();
  const latest = useRef({ config, events, onBridge });
  latest.current = { config, events, onBridge };
  const [bridge] = useState(
    () =>
      new MonacoBridge(page, window, {
        onReady: () => latest.current.events?.onReady?.(),
        onSave: (content) => latest.current.events?.onSave?.(content),
        onModified: () => latest.current.events?.onModified?.(),
      }),
  );

  // A theme switch repaints the editor too, without reloading it.
  useEffect(() => watchMonacoTheme((theme) => bridge.setTheme(theme)), [bridge]);

  useEffect(() => {
    const stop = bridge.listen();
    latest.current.onBridge?.(bridge);
    return () => {
      latest.current.onBridge?.(undefined);
      stop();
    };
  }, [bridge]);

  return (
    <iframe
      className={className ?? "koe-monaco-frame"}
      src={monacoPageUrl(bridge.page)}
      data-monaco-page={bridge.page}
      onLoad={(event) => {
        // The frame's events do not reach the window's guard: the page gets its own (Monaco's edit menu).
        guardFrame(event.currentTarget);
        const config = latest.current.config;
        bridge.connect(iframeFrame(event.currentTarget), config === undefined ? undefined : { ...config, theme: monacoTheme() });
      }}
    />
  );
}
