/*
 * «¿Confías en esta carpeta?», asked right before a project is made on an engine that has no answer for its folder
 * (`settleFolderTrust`, called only by `createProject`): by «Nuevo proyecto» and by «Nueva sesión» with a drafted
 * project alike, each showing it in place of its form while it waits, the folder on a line of its own under the title,
 * with `~` for the home (`abbreviateHome`). «Confiar» or «No confiar» (and Escape); the engine keeps the answer and tells each agent of the project's sessions, so none asks again in its terminal. The
 * Mac's `FolderTrustQuestion`, with the same texts.
 */
import { abbreviateHome } from "@koe/platform";
import { Dialog, useApp, useCanCall } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ReactNode, useMemo, useState } from "react";
import { folderPickerOf } from "./folderPicker";
import type { FolderTrust } from "./newSession";

interface Question {
  readonly folder: string;
  /** The folder as the message shows it, with `~` for the home. */
  readonly shown: string;
  answer(trusted: boolean): void;
}

/**
 * The form's side of the question: `trust`, for `createProject` (or `createSession`), whose `ask` shows it and waits
 * for the user's answer, and `dialog`, what the form shows instead of itself while it is asked (null when it is not).
 */
export function useFolderTrustQuestion(): { readonly trust: FolderTrust; readonly dialog: ReactNode } {
  const t = useText();
  const app = useApp();
  const canCall = useCanCall();
  const [question, setQuestion] = useState<Question | null>(null);
  const trust = useMemo<FolderTrust>(
    () => ({
      canCall,
      ask: async (folder) => {
        const home = (await folderPickerOf(app.client).home?.()) ?? null;
        return new Promise<boolean>((resolve) => {
          setQuestion({
            folder,
            shown: abbreviateHome(folder, home),
            answer: (trusted) => {
              setQuestion(null);
              resolve(trusted);
            },
          });
        });
      },
    }),
    [app, canCall],
  );
  const dialog =
    question === null ? null : (
      <Dialog
        open
        className="koe-folder-trust"
        title={t("folder_trust_title")}
        data-folder={question.folder}
        cancel={{ label: t("folder_trust_decline"), onAction: () => question.answer(false) }}
        primary={{ label: t("folder_trust_trust"), onAction: () => question.answer(true) }}
      >
        <p className="koe-confirm-message" data-field="folder-trust-message">
          {t("folder_trust_message", question.shown)}
        </p>
      </Dialog>
    );
  return { trust, dialog };
}
