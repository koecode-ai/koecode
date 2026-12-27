import { useText } from "@koe/texts";
import { useLayoutEffect } from "react";
import { useApp, useStateValue } from "../hooks";
import { Button } from "../ui/Button";
import { Dialog } from "../ui/Dialog";
import type { UnsavedFile } from "../unsaved";

/** The files named; the rest are counted. */
const SHOWN_FILES = 6;

const nameOf = (path: string): string => path.split(/[\\/]/).filter((part) => part !== "").at(-1) ?? path;

/** One line per file with its session, in the sessions' order by name, then by path. */
function linesOf(files: readonly UnsavedFile[], more: (count: number) => string): string {
  const lines = [...files]
    .sort((a, b) => (a.session ?? "").localeCompare(b.session ?? "", undefined, { numeric: true }) || a.path.localeCompare(b.path))
    .map((file) => (file.session === undefined ? nameOf(file.path) : `${nameOf(file.path)} (${file.session})`));
  return [...lines.slice(0, SHOWN_FILES), ...(lines.length > SHOWN_FILES ? [more(lines.length - SHOWN_FILES)] : [])].join("\n");
}

/**
 * The question before closing the app with unsaved files, the first of all (the Mac's): Enter and Escape stay in the
 * app, and only «Salir sin guardar» loses the changes.
 */
export function UnsavedDialog() {
  const { unsaved } = useApp();
  const t = useText();
  const files = useStateValue(unsaved.question);
  useLayoutEffect(() => unsaved.canAsk(), [unsaved]);
  if (files === null) return null;
  return (
    <Dialog
      open
      className="koe-quit-unsaved"
      role="alertdialog"
      title={t("quit_unsaved_title")}
      primary={{ label: t("cancel"), onAction: () => unsaved.answer(false) }}
      cancel={{ onAction: () => unsaved.answer(false), buttonless: true }}
      footerStart={
        <Button variant="destructive" data-choice="quit_without_saving" onClick={() => unsaved.answer(true)}>
          {t("quit_unsaved_quit")}
        </Button>
      }
    >
      <p className="koe-quit-message">{t("quit_unsaved_files", linesOf(files, (count) => t("quit_unsaved_more", count)))}</p>
    </Dialog>
  );
}
