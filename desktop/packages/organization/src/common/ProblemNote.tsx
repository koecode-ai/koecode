import { Button, Notice } from "@koe/shell";
import { useText } from "@koe/texts";

/** Why the last change did not happen, until it is closed. */
export function ProblemNote({ problem, onClose }: { problem: string; onClose: () => void }) {
  const t = useText();
  return (
    <Notice
      tone="warning"
      role="alert"
      className="koe-problem-note"
      actions={
        <Button variant="link" size="sm" onClick={onClose}>
          {t("close")}
        </Button>
      }
    >
      {problem}
    </Notice>
  );
}
