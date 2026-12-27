import { useRef, useState } from "react";
import "./CodeInput.css";

export interface CodeInputProps {
  length: number;
  label: string;
  disabled?: boolean;
  invalid?: boolean;
  autoFocus?: boolean;
  rejectOverflow?: boolean;
  onComplete(code: string): void;
}

/** One native field for selection, correction, one-time codes and screen readers. */
export function CodeInput({ length, label, disabled, invalid, autoFocus, rejectOverflow, onComplete }: CodeInputProps) {
  const [value, setValue] = useState("");
  const [selection, select] = useState<[number, number]>([0, 0]);
  const input = useRef<HTMLInputElement>(null);
  const update = (raw: string) => {
    if (disabled) return;
    const digits = raw.replace(/\D/g, "");
    if (rejectOverflow && digits.length > length) return;
    const next = digits.slice(0, length);
    setValue(next);
    if (next.length === length && next !== value) onComplete(next);
  };
  return (
    <label className="koe-code-input" data-invalid={invalid && !value || undefined}>
      <input ref={input} aria-label={label} aria-invalid={invalid && !value} autoFocus={autoFocus}
        inputMode="numeric" autoComplete="one-time-code" value={value} disabled={disabled}
        onSelect={({ currentTarget: field }) => select([field.selectionStart ?? 0, field.selectionEnd ?? 0])}
        onChange={event => update(event.target.value)}
        onPaste={event => {
          event.preventDefault();
          const text = event.clipboardData.getData("text/plain");
          if (/\d/.test(text)) update(text);
        }} />
      {Array.from({ length }, (_, i) => (
        <span key={i} aria-hidden="true" data-active={i === selection[0] || undefined}
          data-selected={i >= selection[0] && i < selection[1] || undefined}
          onMouseDown={event => {
            event.preventDefault();
            input.current?.focus();
            input.current?.setSelectionRange(i, i + 1);
          }}>{value[i]}</span>
      ))}
    </label>
  );
}
