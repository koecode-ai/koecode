import { Button, Dialog, FormFooter, FormGroup, ListRow, Notice, Pill } from "@koe/shell";
import { useText } from "@koe/texts";
import { useEffect, useState } from "react";
import { type LicenseEntry, type LicenseList, type LicenseLoader, loadLicenses } from "./licenses";

/*
 * «Licencias»: every piece of others' software the app carries (and the models and voices it downloads), with its
 * license and copyright, as the Mac's LicensesView; opening an entry shows the full text of each of its licenses.
 * Everything is inside the app: no connection needed. It is the shared dialog, as wide as the Mac's sheet
 * (apple/macOS/Views/Settings/HelpSettingsView.swift), with Close as its default button.
 */

/** The dialog's width in px: the Mac's licenses sheet's. */
export const LICENSES_DIALOG_WIDTH = 560;

export interface LicensesViewProps {
  /** Where the list comes from: the app's own (licenses.ts) unless a test gives another. */
  readonly load?: LicenseLoader;
  onClose(): void;
}

type Loaded = { readonly list: LicenseList } | "loading" | "failed";

function title(entry: LicenseEntry): string {
  return entry.version === "" ? entry.name : `${entry.name} ${entry.version}`;
}

export function LicensesView({ load = loadLicenses, onClose }: LicensesViewProps) {
  const t = useText();
  const [loaded, setLoaded] = useState<Loaded>("loading");
  const [open, setOpen] = useState<number | null>(null);
  useEffect(() => {
    let alive = true;
    load().then(
      (list) => {
        if (alive) setLoaded({ list });
      },
      () => {
        if (alive) setLoaded("failed");
      },
    );
    return () => {
      alive = false;
    };
  }, [load]);

  const list = typeof loaded === "object" ? loaded.list : null;
  const entry = list !== null && open !== null ? list.entries[open] : undefined;
  return (
    <Dialog
      open
      title={t("settings_licenses")}
      width={LICENSES_DIALOG_WIDTH}
      data-dialog="licenses"
      primary={{ label: t("close"), onAction: onClose }}
      cancel={{ onAction: onClose, buttonless: true }}
    >
      <div className="koe-distribution-stack">
        {loaded === "loading" && <FormFooter role="status">{t("licenses_loading")}</FormFooter>}
        {loaded === "failed" && <Notice tone="error">{t("licenses_failed")}</Notice>}
        {list !== null && entry !== undefined && <LicenseDetail list={list} entry={entry} onBack={() => setOpen(null)} />}
        {list !== null && entry === undefined && (
          <>
            <FormFooter>{t("licenses_header")}</FormFooter>
            {/* As the Mac's LicenseRow (apple/Shared/Views/LicensesView.swift): the name, its license in a
                capsule at the trailing edge, and the first copyright line (or the attribution) under it. */}
            <FormGroup data-licenses="list" footer={t("licenses_footer")}>
              {list.entries.map((e, index) => {
                const note = e.copyright !== "" ? e.copyright.split("\n")[0] : e.attribution;
                return (
                  <ListRow
                    key={`${e.origin} ${e.name} ${e.version}`}
                    data-license-entry={e.name}
                    title={<span data-license="name">{title(e)}</span>}
                    subtitle={
                      note === undefined ? undefined : <span data-license={e.copyright !== "" ? "copyright" : "attribution"}>{note}</span>
                    }
                    tooltip={note}
                    accessory={<Pill data-license="license">{e.license}</Pill>}
                    onSelect={() => setOpen(index)}
                  />
                );
              })}
            </FormGroup>
          </>
        )}
      </div>
    </Dialog>
  );
}

/** One entry: its license, copyright and attribution, and the full text of each of its licenses. */
function LicenseDetail({ list, entry, onBack }: { list: LicenseList; entry: LicenseEntry; onBack(): void }) {
  const t = useText();
  return (
    <div className="koe-distribution-stack" data-licenses="detail">
      <Button className="koe-distribution-back" variant="link" icon="chevron.left" data-action="back" onClick={onBack}>
        {t("licenses_back")}
      </Button>
      <div className="koe-distribution-license-head">
        <h3 className="koe-distribution-license-title" data-license="name">
          {title(entry)}
        </h3>
        <Pill data-license="license">{entry.license}</Pill>
      </div>
      {entry.copyright !== "" && (
        <div className="koe-distribution-license-copyright" data-license="copyright">
          {entry.copyright}
        </div>
      )}
      {entry.attribution !== undefined && (
        <div className="koe-distribution-license-copyright" data-license="attribution">
          {entry.attribution}
        </div>
      )}
      {entry.delivery === "downloaded" && <FormFooter>{t("licenses_downloaded")}</FormFooter>}
      {entry.texts.map((key) => {
        const text = list.texts[key];
        return text === undefined ? null : (
          <FormGroup key={key} className="koe-distribution-license-text" title={text.title}>
            <pre data-license-text={key}>{text.text}</pre>
          </FormGroup>
        );
      })}
    </div>
  );
}
