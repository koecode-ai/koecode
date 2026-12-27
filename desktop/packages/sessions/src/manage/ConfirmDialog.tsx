/*
 * A question before something that cannot be undone (delete a session, close one that works): the shared `Dialog`
 * with its message, Cancel and the action at the trailing edge (destructive in the system red). Enter does it,
 * Escape cancels.
 */
import { Dialog } from "@koe/shell";

export interface ConfirmDialogProps {
  /** Already in the app's language. */
  readonly title: string;
  readonly message: string;
  /** The text of the button that does it. */
  readonly confirm: string;
  /** The action destroys something: its button says so. */
  readonly destructive?: boolean;
  onConfirm(): void;
  onCancel(): void;
}

export function ConfirmDialog({ title, message, confirm, destructive = false, onConfirm, onCancel }: ConfirmDialogProps) {
  return (
    <Dialog
      open
      className="koe-confirm"
      title={title}
      role="alertdialog"
      primary={{ label: confirm, onAction: onConfirm, destructive }}
      cancel={{ onAction: onCancel }}
    >
      <p className="koe-confirm-message">{message}</p>
    </Dialog>
  );
}
