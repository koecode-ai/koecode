/*
 * The app's theme (the Mac's `AppTheme` and `@AppStorage("appTheme")`): System, Light or
 * Dark, Dark by default. It belongs to this computer, not to an engine: it is kept in this feature's store in
 * the app's data, and applied to the page at once (CSS `color-scheme`, which every `light-dark()` colour of
 * the window follows) and to the window's frame through the crate (`set_theme`).
 */
import type { FeatureStore } from "@koe/shell";
import type { TextKey } from "@koe/texts";
import { invoke, isTauri } from "@tauri-apps/api/core";

/** The plugin of this feature's crate (crates/koe-organization). */
const ORGANIZATION_PLUGIN = "koe-organization";

export type AppTheme = "system" | "light" | "dark";

/** In the Mac's order (`AppTheme.allCases`). */
export const APP_THEMES: readonly AppTheme[] = ["system", "light", "dark"];

/** The Mac's default (`appTheme = .dark`). */
export const DEFAULT_THEME: AppTheme = "dark";

/** The key in the feature's store (the Mac's `@AppStorage("appTheme")`). */
export const THEME_KEY = "appTheme";

/** The text key of each theme's name. */
export const THEME_TITLES: Readonly<Record<AppTheme, TextKey>> = { system: "theme_system", light: "theme_light", dark: "theme_dark" };

/** The theme kept in `value`; the default when there is none or it is not one. */
export function themeOf(value: unknown): AppTheme {
  return APP_THEMES.includes(value as AppTheme) ? (value as AppTheme) : DEFAULT_THEME;
}

/** The CSS `color-scheme` of a theme: the system's choice for System. */
export function colorSchemeOf(theme: AppTheme): string {
  return theme === "system" ? "light dark" : theme;
}

/**
 * How the window's frame follows the theme: the crate's `set_theme` (None for System). Outside Tauri (the
 * tests, `vite dev` in a browser) there is no frame to change; the tests may put their own in place.
 */
export const WindowTheme = {
  set: (theme: AppTheme): Promise<void> => (isTauri() ? invoke<void>(`plugin:${ORGANIZATION_PLUGIN}|set_theme`, { theme }) : Promise.resolve()),
};

/** Applies `theme` to the page and to the window's frame. A frame that cannot change leaves the page as it is. */
export function applyTheme(theme: AppTheme, root: HTMLElement | undefined = globalThis.document?.documentElement): void {
  if (root !== undefined) {
    root.style.colorScheme = colorSchemeOf(theme);
    root.dataset["theme"] = theme;
  }
  WindowTheme.set(theme).catch(() => {});
}

/** The theme kept in `store`, applied (the feature's `start`, at launch). */
export function applyStoredTheme(store: FeatureStore): AppTheme {
  const theme = themeOf(store.get(THEME_KEY));
  applyTheme(theme);
  return theme;
}

/** Chooses `theme`: kept in `store` and applied at once. */
export function chooseTheme(store: FeatureStore, theme: AppTheme): void {
  store.set(THEME_KEY, theme);
  applyTheme(theme);
}
