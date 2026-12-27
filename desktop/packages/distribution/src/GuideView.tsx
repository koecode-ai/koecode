import { Markdown } from "@koe/organization";
import { Dialog, Icon, useStateValue } from "@koe/shell";
import { useText, useTexts } from "@koe/texts";
import { Fragment, type MouseEvent } from "react";
import { type GuidePage, guideEntry, guideIllustration, guideLinkTarget, guidePage, guidePageBody, guideSections, selectGuidePage } from "./guide";
import { WHATS_NEW_RELEASES, type WhatsNewRelease, releaseNotes } from "./whatsNew";

/** The guide's width in px: the index and a page side by side. */
const GUIDE_DIALOG_WIDTH = 920;
/** The px size of a page's symbol in the index (the sidebar's rows'). */
const INDEX_ICON_SIZE = 16;
/** What's new's width in px. */
const WHATS_NEW_DIALOG_WIDTH = 560;

/** A press on a `koe-guide:<page>` link of the page's text (the Markdown shows links as spans with the address as help). */
function followGuideLink(event: MouseEvent<HTMLElement>): void {
  const link = (event.target as HTMLElement).closest<HTMLElement>(".koe-md-link");
  const target = link === null ? undefined : guideLinkTarget(link.title);
  if (target !== undefined) selectGuidePage(target);
}

/** All the releases' notes, newest first, one after another. */
function ReleaseNotesList({ releases }: { releases: readonly WhatsNewRelease[] }) {
  const t = useText();
  const { language } = useTexts();
  if (releases.length === 0) return <p data-guide="empty">{t("whats_new_empty")}</p>;
  return (
    <>
      {releases.map((release) => (
        <section key={release.version} data-release={release.version} className="koe-distribution-release">
          <Markdown text={releaseNotes(release, language)} />
        </section>
      ))}
    </>
  );
}

/** A page's illustration, as the Mac's: the light or the dark drawing, whichever the app's appearance shows. */
function PageIllustration({ page }: { page: GuidePage }) {
  const art = guideIllustration(page);
  if (art === undefined) return null;
  return (
    <div className="koe-distribution-guide-art" aria-hidden="true">
      <img className="koe-distribution-guide-art-light" src={art.light} alt="" />
      <img className="koe-distribution-guide-art-dark" src={art.dark} alt="" />
    </div>
  );
}

/**
 * «Guía de KoeCode» (the Mac's GuideView): the generated index's sections and their pages on the leading side, each page with its
 * symbol and rows like the app's sidebar, and the page on the other, under the Mac's illustration, in the app's
 * language. «Novedades» shows every version's notes. Close, or Escape, closes it.
 */
export function GuideView({ onClose }: { onClose(): void }) {
  const t = useText();
  const { language } = useTexts();
  const page = useStateValue(guidePage);
  const entry = guideEntry(page, language);
  const body = entry?.hasBody === false ? null : guidePageBody(page, language);
  return (
    <Dialog
      open
      title={t("guide_title")}
      width={GUIDE_DIALOG_WIDTH}
      data-dialog="guide"
      primary={{ label: t("close"), onAction: onClose }}
      cancel={{ onAction: onClose, buttonless: true }}
    >
      <div className="koe-distribution-guide">
        <nav className="koe-distribution-guide-index" aria-label={t("guide_title")}>
          {guideSections(language).map((section) => (
            <Fragment key={section.id}>
              <div className="koe-distribution-guide-section" data-guide-section={section.id}>
                {section.title}
              </div>
              {section.pages.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className="koe-distribution-guide-link"
                  data-guide-page={item.id}
                  aria-current={item.id === page ? "page" : undefined}
                  onClick={() => selectGuidePage(item.id)}
                >
                  {item.symbol !== undefined && <Icon name={item.symbol} size={INDEX_ICON_SIZE} className="koe-distribution-guide-link-icon" />}
                  <span className="koe-distribution-guide-link-title">{item.title}</span>
                </button>
              ))}
            </Fragment>
          ))}
        </nav>
        <article className="koe-distribution-guide-page" data-guide-shown={page} onClick={followGuideLink}>
          <PageIllustration page={page} />
          <h2 className="koe-distribution-guide-title">{entry?.title}</h2>
          {entry?.hasBody === false ? (
            <ReleaseNotesList releases={WHATS_NEW_RELEASES} />
          ) : body === null ? (
            <p data-guide="unavailable">{t("guide_unavailable")}</p>
          ) : (
            <Markdown text={body} />
          )}
        </article>
      </div>
    </Dialog>
  );
}

/**
 * «Novedades»: the notes of the releases given, newest first, and Continue. `ownNotes`
 * false says the current version has none of its own (Help › What's new then shows the latest).
 */
export function WhatsNewView({ releases, ownNotes = true, onClose }: { releases: readonly WhatsNewRelease[]; ownNotes?: boolean; onClose(): void }) {
  const t = useText();
  return (
    <Dialog
      open
      title={t("whats_new_title")}
      width={WHATS_NEW_DIALOG_WIDTH}
      data-dialog="whats_new"
      primary={{ label: t("whats_new_continue"), onAction: onClose }}
      cancel={{ onAction: onClose, buttonless: true }}
    >
      <div className="koe-distribution-whats-new">
        {!ownNotes && releases.length > 0 && <p data-whats-new="latest">{t("whats_new_none_yet")}</p>}
        <ReleaseNotesList releases={releases} />
      </div>
    </Dialog>
  );
}
