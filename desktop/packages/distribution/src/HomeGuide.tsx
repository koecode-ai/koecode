/*
 * What the guide gives the empty home: the voice card, whose button opens the guide on «Talking to the agent» (how
 * voice works and where its button is, said once, in the guide), and under the cards the guide's links: the guide on
 * its first page, and what Koe can do (the guide on Koe's page).
 */
import { Button, HomeCard, HomeTextSymbol, type SlotContribution, slot } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { openGuideAt } from "./dialogs";
import { GUIDE_KOE, GUIDE_QUICKSTART, GUIDE_VOICE } from "./guide";

export const homeVoiceSlot: SlotContribution = slot("window.homeCards", { id: "voice", order: 20, render: () => <HomeVoiceCard /> });

export const homeGuideLinksSlot: SlotContribution = slot("window.homeFoot", { id: "guide", order: 20, render: () => <HomeGuideLinks /> });

function HomeVoiceCard(): ReactNode {
  const t = useText();
  // «… click {0} and talk»: the voice button where {0} is.
  const [before, after = ""] = t("home_voice_text", "{0}").split("{0}");
  return (
    <HomeCard
      id="voice"
      art="voice"
      title={t("home_voice_title")}
      text={
        <>
          {before}
          <HomeTextSymbol icon="waveform" label={t("home_voice_button")} />
          {after}
        </>
      }
      action={{ label: t("home_voice_action"), icon: "questionmark.circle", onClick: () => openGuideAt(GUIDE_VOICE) }}
    />
  );
}

function HomeGuideLinks(): ReactNode {
  const t = useText();
  return (
    <nav className="koe-home-guide-links" aria-label={t("guide_title")}>
      <Button variant="plain" icon="books.vertical" className="koe-home-guide-link" data-action="open-guide" onClick={() => openGuideAt(GUIDE_QUICKSTART)}>
        {t("guide_title")}
      </Button>
      <span className="koe-home-guide-links-separator" aria-hidden="true">
        ·
      </span>
      <Button variant="plain" icon="pawprint" className="koe-home-guide-link" data-action="open-guide-koe" onClick={() => openGuideAt(GUIDE_KOE)}>
        {t("home_koe_link")}
      </Button>
    </nav>
  );
}
