/*
 * «Sobre Koe» (the Mac's `AboutKoeView`): the living fox at a size where its pixels show (6 px per art pixel, with its
 * paws), who Koe is and, when the engine has one, the folder of its memory (the `path` of Koe's session on its engine's
 * machine). The shared `Dialog`, closed by its button, Enter or Escape.
 */
import { Dialog, KoeFox } from "@koe/shell";
import { useText } from "@koe/texts";

export function AboutKoeDialog({ memoryFolder, onClose }: { memoryFolder: string | undefined; onClose(): void }) {
  const t = useText();
  return (
    <Dialog
      open
      className="koe-about-koe"
      title={t("orchestrator_session_name")}
      primary={{ label: t("close"), onAction: onClose }}
      cancel={{ onAction: onClose, buttonless: true }}
    >
      <div className="koe-about-koe-body">
        <KoeFox paws scale={6} className="koe-about-koe-fox" />
        <p className="koe-about-koe-tagline">{t("about_koe_tagline")}</p>
        <p className="koe-about-koe-story">{t("about_koe_story")}</p>
        {memoryFolder !== undefined && <p className="koe-about-koe-memory">{t("about_koe_memory", memoryFolder)}</p>}
      </div>
    </Dialog>
  );
}
