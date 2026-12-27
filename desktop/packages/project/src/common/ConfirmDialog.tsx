/*
 * A question before something that loses work (close a shell, discard changes, delete a file, close an unsaved
 * file): the shared `Dialog` with its title, its message, «Cancelar», an alternative if there is one, and the action,
 * in the system red when it destroys something. «Cancelar» has the focus, so Enter never destroys by accident; Escape
 * cancels.
 */
import { Button, Dialog } from "@koe/shell";
import { useCallback, useMemo, useRef } from "react";

export interface ConfirmDialogProps {
  /** Already in the app's language. */
  readonly title: string;
  readonly message: string;
  /** The text of the button that does it. */
  readonly confirm: string;
  /** The text of the one that does not; «Cancelar» unless said. */
  readonly cancel?: string;
  readonly disabled?: boolean;
  /** The action destroys something: its button says so. */
  readonly destructive?: boolean;
  /**
   * A third way out, at the leading edge of the buttons (the editor's «Descartar», with «Cancelar» and «Guardar» at
   * the trailing one, as the Mac's unsaved-changes question).
   */
  readonly alternative?: { readonly label: string; readonly destructive?: boolean; onChoose(): void };
  onConfirm(): void;
  onCancel(): void;
}

export function ConfirmDialog({ title, message, confirm, cancel, disabled, destructive = false, alternative, onConfirm, onCancel }: ConfirmDialogProps) {
  const panel = useRef<HTMLDivElement | null>(null);
  // The shared dialog draws «Cancelar» and the action itself: they keep the `data-action` hooks of the package's
  // dialogs, and «Cancelar» takes the focus when the dialog opens.
  const tag = useCallback((node: HTMLDivElement | null) => {
    panel.current = node;
    node?.querySelector(".koe-ui-dialog-cancel")?.setAttribute("data-action", "cancel");
    node?.querySelector(".koe-ui-dialog-primary")?.setAttribute("data-action", "confirm");
  }, []);
  const cancelButton = useMemo(
    () => ({
      get current() {
        return panel.current?.querySelector<HTMLElement>(".koe-ui-dialog-cancel") ?? null;
      },
    }),
    [],
  );
  return (
    <Dialog
      open
      ref={tag}
      role="alertdialog"
      className="koe-project-confirm"
      title={title}
      primary={{ label: confirm, disabled, destructive, onAction: onConfirm }}
      cancel={{ onAction: onCancel, label: cancel }}
      initialFocus={cancelButton}
      footerStart={
        alternative === undefined ? undefined : (
          <Button data-action="alternative" variant={alternative.destructive === true ? "destructive" : "default"} onClick={alternative.onChoose}>
            {alternative.label}
          </Button>
        )
      }
    >
      {message === "" ? null : <span className="koe-project-confirm-message">{message}</span>}
    </Dialog>
  );
}
