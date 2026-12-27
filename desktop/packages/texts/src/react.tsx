import { createContext, useContext, type ReactNode } from "react";
import type { Texts, Translate } from "./texts";

const TextsContext = createContext<Texts | null>(null);

/** Gives the app's texts to every component below it. The app mounts one at its root. */
export function TextsProvider({ texts, children }: { texts: Texts; children?: ReactNode }) {
  return <TextsContext.Provider value={texts}>{children}</TextsContext.Provider>;
}

/** The app's texts. Fails outside a TextsProvider, so a component never shows keys by mistake. */
export function useTexts(): Texts {
  const texts = useContext(TextsContext);
  if (texts === null) throw new Error("useTexts needs a TextsProvider above the component");
  return texts;
}

/** The translate function: `const t = useText(); t("settings")`. */
export function useText(): Translate {
  return useTexts().t;
}
