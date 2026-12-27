import type { ConnectionLogger } from "@koe/koewire-client";
import { Component, type ReactNode } from "react";
import type { SlotContext, SlotId, ViewId, ViewProps } from "../feature";
import { useApp } from "../hooks";

interface GuardProps {
  /** What is being painted, for the log (`slot:session.statusBar/git`). */
  readonly what: string;
  readonly log: ConnectionLogger;
  readonly children?: ReactNode;
}

/**
 * The error limit around each contribution: one that throws while painting disappears, alone, and
 * the error goes to the app's log. The rest of the window goes on.
 */
export class ContributionGuard extends Component<GuardProps, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true };
  }

  override componentDidCatch(error: unknown): void {
    this.props.log("contribution_failed", { what: this.props.what, error: String(error) });
  }

  override render(): ReactNode {
    return this.state.failed ? null : this.props.children;
  }
}

/** Calls `render` while painting, so that what it throws is the guard's to catch. */
function Painted({ render }: { render: () => ReactNode }): ReactNode {
  return render();
}

/**
 * A named slot: paints what the features contributed to it, in their order, each with the slot's context
 * and inside its own error limit. A slot nobody contributes to paints nothing and takes no space.
 *
 *     <Slot id="session.statusBar" ctx={{ ref }} />
 */
export function Slot<S extends SlotId>({ id, ctx }: { id: S; ctx: SlotContext<S> }) {
  const app = useApp();
  const contributions = app.composition.slot(id);
  if (contributions.length === 0) return null;
  return (
    <div className="koe-slot" data-slot={id}>
      {contributions.map((contribution) => (
        <ContributionGuard key={contribution.id} what={`slot:${id}/${contribution.id}`} log={app.log}>
          <Painted render={() => contribution.render(ctx)} />
        </ContributionGuard>
      ))}
    </div>
  );
}

/**
 * One of the shell's replaceable views: the override a feature registered for it (`Feature.views`), or `children`
 * (the shell's minimal one). An override that fails to paint leaves the shell's in its place.
 */
export function ReplaceableView<V extends ViewId>({ id, props, children }: { id: V; props: ViewProps[V]; children: ReactNode }) {
  const app = useApp();
  const override = app.composition.view(id);
  if (override === undefined) return children;
  return (
    <ViewGuard what={`view:${id}`} log={app.log} fallback={children}>
      <Painted render={() => override.render(props)} />
    </ViewGuard>
  );
}

class ViewGuard extends Component<GuardProps & { fallback: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true };
  }

  override componentDidCatch(error: unknown): void {
    this.props.log("contribution_failed", { what: this.props.what, error: String(error) });
  }

  override render(): ReactNode {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
