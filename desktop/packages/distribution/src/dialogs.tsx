import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import { APP_NAME, type AppContext, Button, Dialog, useStateValue } from "@koe/shell";
import { TextsProvider, createTexts, useText } from "@koe/texts";
import { createRoot } from "react-dom/client";
import appIcon from "../../../src-tauri/icons/128x128@2x.png";
import type { LicenseLoader } from "./licenses";
import { type GuidePage, selectGuidePage } from "./guide";
import { GuideView, WhatsNewView } from "./GuideView";
import { LicensesView } from "./LicensesView";
import { type UpdateFlow, updateFlow } from "./updates";
import { VersionFacts, useAppVersion } from "./UpdatesSection";
import { whatsNewShown } from "./whatsNew";

/*
 * «Acerca de KoeCode», «Licencias», the KoeCode guide and What's new: dialogs over the whole window, opened from the
 * Help menu (Licenses also from «Acerca de», the guide also from the «?» at the foot of the session's rail). The window's own views (the sessions, Settings) come and go, so the dialogs live in a root of their
 * own that the feature mounts when the app starts.
 */

export type DistributionDialog = "about" | "licenses" | "guide" | "whats_new";

const openDialog = new StateValue<DistributionDialog | null>(null);

/** The dialog open now, if any. */
export const distributionDialog: ReadonlyState<DistributionDialog | null> = openDialog;

/** Opens «Acerca de», «Licencias», the guide or What's new (null: closes it). */
export function showDialog(dialog: DistributionDialog | null): void {
  openDialog.set(dialog);
}

/** Opens the guide on `page`. */
export function openGuideAt(page: GuidePage): void {
  selectGuidePage(page);
  showDialog("guide");
}

export interface AboutViewProps {
  readonly flow?: UpdateFlow;
  onLicenses(): void;
  onClose(): void;
}

/** The px size of the app's icon in «Acerca de», the standard About panel's. */
const ABOUT_ICON_SIZE = 96;

/**
 * «Acerca de», on the shared dialog: the app's icon and name, its version as a
 * label/value row, its copyright, and «Licencias» at the leading edge of the footer. Close is the default button
 * (it takes the focus, and Enter runs it); Escape closes too.
 */
export function AboutView({ flow = updateFlow(), onLicenses, onClose }: AboutViewProps) {
  const t = useText();
  const version = useAppVersion(flow);
  return (
    <Dialog
      open
      title={t("help_about")}
      data-dialog="about"
      primary={{ label: t("close"), onAction: onClose }}
      cancel={{ onAction: onClose, buttonless: true }}
      footerStart={
        <Button data-action="licenses" icon="doc.text" onClick={onLicenses}>
          {t("settings_licenses")}
        </Button>
      }
    >
      <div className="koe-distribution-about">
        <img className="koe-distribution-icon" src={appIcon} alt="" width={ABOUT_ICON_SIZE} height={ABOUT_ICON_SIZE} />
        <div className="koe-distribution-name" data-about="name">
          {APP_NAME}
        </div>
        <VersionFacts version={version} />
        <div className="koe-distribution-copyright" data-about="copyright">
          {t("about_copyright")}
        </div>
      </div>
    </Dialog>
  );
}

const close = () => showDialog(null);
const toLicenses = () => showDialog("licenses");

/** The dialog open now, over the whole window. */
export function DistributionDialogs({ flow, licenses }: { flow?: UpdateFlow; licenses?: LicenseLoader }) {
  const dialog = useStateValue(distributionDialog);
  const news = useStateValue(whatsNewShown);
  switch (dialog) {
    case null:
      return null;
    case "about":
      return <AboutView {...(flow === undefined ? {} : { flow })} onLicenses={toLicenses} onClose={close} />;
    case "licenses":
      return <LicensesView {...(licenses === undefined ? {} : { load: licenses })} onClose={close} />;
    case "guide":
      return <GuideView onClose={close} />;
    case "whats_new":
      return <WhatsNewView releases={news.releases} ownNotes={news.ownNotes} onClose={close} />;
  }
}

/**
 * Mounts the dialogs in a root of their own, with the app's texts. What it returns unmounts them. Nothing without
 * a document.
 */
export function mountDistributionDialogs(app: Pick<AppContext, "t" | "language">): () => void {
  if (typeof document === "undefined") return () => {};
  const host = document.createElement("div");
  host.className = "koe-distribution-dialogs";
  document.body.appendChild(host);
  const root = createRoot(host);
  // The app's texts resolve through its `t`; whether a key exists, from the generated tables that `t` reads.
  const texts = { language: app.language, t: app.t, has: createTexts(app.language).has };
  root.render(
    <TextsProvider texts={texts}>
      <DistributionDialogs />
    </TextsProvider>,
  );
  return () => {
    showDialog(null);
    root.unmount();
    host.remove();
  };
}
