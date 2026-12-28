import { KOE_FOX_COLUMNS, KoeFox, Popover, ProjectBadge, Slot, engineStatusLabel } from "@koe/shell";
import { type EngineView, isKoe } from "@koe/state";
import { useText } from "@koe/texts";
import type { Project, Session } from "@koecode/koewire";
import { type RefObject, useLayoutEffect, useRef } from "react";
import { sessionStatus, sessionTint } from "../sessionStatus";
import "./SessionAvatar.css";

// One CSS pixel per fox column fixes the scale of the iPhone's 24:31:38 proportions.
// The ring and face share the target's centre, even when their diameters are fractional.
const unit = KOE_FOX_COLUMNS / 24;
const stroke = 2 * unit;
const face = 31 * unit;
const ring = { cx: "50%", cy: "50%", r: (38 * unit - stroke) / 2 };

interface Props {
  open: boolean;
  setOpen(open: boolean): void;
  engine: EngineView;
  session: Session;
  project: Project | undefined;
  menu: RefObject<HTMLButtonElement | null>;
}

export function SessionAvatar({ engine, session, project, menu, open, setOpen }: Props) {
  const t = useText();
  const anchor = useRef<HTMLButtonElement>(null);
  const value = engine.snapshot.presentation;
  const connected = value.state === "connected";
  const attempting = value.state === "connecting" || value.state === "reconnecting";
  const label = engineStatusLabel(engine, t);
  const color = sessionTint(value, sessionStatus(session).color);

  useLayoutEffect(() => {
    // Recovery removes the trigger too. Keep keyboard navigation in the title.
    if (connected && open) {
      setOpen(false);
      if (document.activeElement === document.body) menu.current?.focus({ preventScroll: true });
    }
  }, [connected, open, menu, setOpen]);

  const koe = isKoe(session);
  const avatar = (
    <span className="koe-session-avatar" data-phase={value.state} data-color={color}
      style={connected ? { color: `var(--koe-system-${color})` } : undefined} aria-hidden="true">
      <svg width="100%" height="100%" fill="none" stroke="currentColor" strokeWidth={stroke}>
        {koe && <circle cx="50%" cy="50%" r={face / 2} fill="var(--koe-avatar-face)" stroke="none" />}
        {attempting && <circle {...ring} opacity=".18" />}
        <circle {...ring} pathLength="100" strokeDasharray={attempting ? "38 62" : undefined} strokeLinecap="round" />
      </svg>
      <span className="koe-avatar-face" style={koe ? undefined : { clipPath: `circle(${face / 2}px)` }}>
        {koe ? <KoeFox paws className="koe-session-title-fox" /> :
          <ProjectBadge engineId={engine.engineId} project={project} name={session.name} size={face} />}
      </span>
    </span>
  );

  if (connected) return <span className="koe-avatar-target" role="img" aria-label={label}>{avatar}</span>;
  return (
    <>
      <button ref={anchor} type="button" className="koe-avatar-target" aria-label={label}
        aria-description={t("engine_notice_hint")} title={label} aria-expanded={open}
        onClick={() => setOpen(!open)}>
        {avatar}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} align="start" label={label}
        width={330} className="koe-connection-flyout">
        <Slot id="engine.offlineExplanation" ctx={{ engineId: engine.engineId, dismiss: () => { setOpen(false); anchor.current?.focus(); } }} />
      </Popover>
    </>
  );
}
