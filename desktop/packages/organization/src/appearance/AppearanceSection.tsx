import { type IconName, Segmented, useAppContext } from "@koe/shell";
import { useText } from "@koe/texts";
import { useState } from "react";
import { APP_THEMES, type AppTheme, THEME_KEY, THEME_TITLES, chooseTheme, themeOf } from "./Appearance";
import "./appearance.css";

/** The id of the section «Apariencia» in Settings › General. */
export const APPEARANCE_SECTION_ID = "organization.appearance";

/** Each theme's symbol (the Mac's `AppTheme.icon`, SharedGeneralSettingsView.swift). */
const THEME_SYMBOLS: Readonly<Record<AppTheme, IconName>> = { system: "rectangle.on.rectangle", light: "sun.max", dark: "moon" };

/**
 * «Apariencia» in Settings › General (the Mac's `SharedAppearanceSection`): the shared segmented
 * picker of System, Light and Dark, drawn as the Mac's (SharedGeneralSettingsView.swift), with the
 * Mac's footer. The arrow keys move the choice, and the theme applies at once. A setting of this computer, so it
 * is an app section, not one under the engine picker.
 */
export function AppearanceSection() {
  const t = useText();
  const app = useAppContext();
  const store = app.store("organization");
  const [theme, setTheme] = useState<AppTheme>(() => themeOf(store.get(THEME_KEY)));
  const choose = (chosen: AppTheme) => {
    setTheme(chosen);
    chooseTheme(store, chosen);
  };
  return (
    <div className="koe-appearance">
      <Segmented<AppTheme>
        className="koe-appearance-themes"
        aria-label={t("appearance")}
        value={theme}
        onChange={choose}
        items={APP_THEMES.map((option) => ({ value: option, label: t(THEME_TITLES[option]), icon: THEME_SYMBOLS[option], attributes: { "data-theme": option } }))}
      />
    </div>
  );
}
