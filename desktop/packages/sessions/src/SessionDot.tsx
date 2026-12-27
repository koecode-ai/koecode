import { StatusDot, engineStatusLabel } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { useText } from "@koe/texts";
import { type StatusColor, sessionTint } from "./sessionStatus";

export function SessionDot({ engine, color: sessionColor, size, className, title }: {
  engine: EngineView | undefined;
  color: StatusColor | undefined;
  size?: number;
  className?: string;
  title?: string | undefined;
}) {
  const t = useText();
  if (!engine) return null;
  const value = engine.snapshot.presentation;
  const color = sessionTint(value, sessionColor);
  if (!color) return null;
  const label = value.state === "connected" ? undefined : engineStatusLabel(engine, t);
  return <StatusDot className={className} size={size} label={label} title={label ?? title} data-color={color}
    {...(color === "gray" ? { state: "stopped" as const } : { tint: color })} />;
}
