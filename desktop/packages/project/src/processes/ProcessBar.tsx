/*
 * The processes in the project's bar: the Mac's `ProjectBarView` process
 * items in the slot `session.projectBar`, after the plans' chips. One chip per process with its dot and its name
 * (a click opens the processes dock on it, or closes it when it is the one shown) and its button to start or stop
 * it; with no process yet, «Añadir proceso». The chips keep their whole names and slide sideways when they do not fit,
 * the failed and the running first (`barOrder`).
 * The dock itself goes in the slot `session.dock`; the bar holds the editor and the questions, which the dock asks
 * for too, so that they stay while the dock is closed.
 *
 * The project's `process.list` is held while the bar is on screen; every action goes to the engine and the chips,
 * the tabs and the terminal change only by its `process.upsert` / `process.removed`.
 */
import { type SessionRef } from "@koe/state";
import { Button, Dialog, Icon, slot, useCanCall, useClientState, useEngine, useHeldList, useNavigation, useSlidingRow } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ProjectProcess, RpcMethods } from "@koecode/koewire";
import { useLayoutEffect, useMemo, useRef } from "react";
import { ProcessDraft, ProcessPhase, processPhase } from "./ProcessDraft";
import { ProcessEditor } from "./ProcessEditor";
import { ProcessScopeRef, processLists } from "./ProcessList";
import { barOrder } from "./barOrder";
import { ProcessesPanel, shownProcess } from "./ProcessesPanel";
import { useProcessDock } from "./processDock";
import { ProcessStateDot, processStateView } from "./processState";
import { useProcessActions } from "./useProcessActions";
import "./processes.css";

/** Where the processes go in the bar: after the plans (order 10), as in the Mac's `ProjectBarView`. */
export const PROCESS_CHIPS_ORDER = 20;

export function ProcessBar({ engineId, projectId }: { engineId: string; projectId: string }) {
  const canCall = useCanCall();
  if (!canCall(engineId, RpcMethods.ProcessList.name)) return null;
  return <HeldProcessBar engineId={engineId} projectId={projectId} />;
}

/** The session on screen when it is on `engineId`: the one whose Web tab a process's page opens in. */
function useShownSession(engineId: string): SessionRef | null {
  const { selected } = useNavigation();
  return selected !== null && selected.engineId === engineId ? selected : null;
}

/** `processes` in the bar's order, taken when `session` comes on screen and kept while it stays. */
function useBarOrder(processes: readonly ProjectProcess[], session: string | undefined): readonly ProjectProcess[] {
  const shown = useRef<{ session: string | undefined; ids: readonly string[] }>({ session, ids: [] });
  const ordered = barOrder(processes, shown.current.session === session ? shown.current.ids : []);
  useLayoutEffect(() => {
    shown.current = { session, ids: ordered.map((process) => process.id) };
  });
  return ordered;
}

function HeldProcessBar({ engineId, projectId }: { engineId: string; projectId: string }) {
  const t = useText();
  const canCall = useCanCall();
  const connected = useEngine(engineId)?.isConnected ?? false;
  const list = useHeldList(engineId, processLists, ProcessScopeRef.of(projectId));
  const processes = list?.processes ?? [];
  const { dock, update } = useProcessDock(engineId, projectId);
  const session = useShownSession(engineId);
  const actions = useProcessActions(engineId, projectId, session, update);
  const ordered = useBarOrder(processes, session?.sessionId);
  const row = useRef<HTMLDivElement | null>(null);
  useSlidingRow(row);
  const { open, editing, deleting, actionError } = dock;
  const selected = shownProcess(processes, dock.selection);

  const showProcess = (processId: string) => {
    if (open && selected?.id === processId) update({ open: false });
    else update({ selection: processId, open: true });
  };

  return (
    <div className="koe-processes" data-engine={engineId} data-project={projectId} data-open={open}>
      <div ref={row} className="koe-process-chips koe-ui-sliding-row">
        {ordered.map((process) => (
          <ProcessChip
            key={process.id}
            process={process}
            shown={open && process.id === selected?.id}
            enabled={connected}
            onOpen={() => showProcess(process.id)}
            onToggle={() => actions.act(ProcessPhase.isAlive(processPhase(process)) ? "stop" : "start", process)}
          />
        ))}
        {processes.length === 0 && list !== undefined && canCall(engineId, RpcMethods.ProcessDefine.name) ? (
          <Button
            variant="plain"
            size="sm"
            icon="plus"
            className="koe-process-add"
            data-action="add-process"
            disabled={!connected}
            onClick={() => update({ open: true, editing: ProcessDraft.create() })}
          >
            {t("process_add")}
          </Button>
        ) : null}
      </div>
      {editing !== null ? (
        <ProcessEditor
          draft={editing}
          processes={processes}
          calls={actions.calls}
          onCancel={() => update({ editing: null })}
          onSaved={(processId) => update({ editing: null, selection: processId, open: true })}
        />
      ) : null}
      {deleting !== null ? (
        <DeleteProcess
          process={deleting}
          onCancel={() => update({ deleting: null })}
          onDelete={() => {
            update({ deleting: null });
            actions.remove(deleting);
          }}
        />
      ) : null}
      {actionError !== null ? <ActionFailed message={actionError} onClose={() => update({ actionError: null })} /> : null}
    </div>
  );
}

/**
 * The processes dock of the session on screen (slot `session.dock`), while it is open. The bar's chips open and
 * close it. It reads the project's process list the bar holds and does not hold it itself: a list is held once, so
 * that the dock closing would let it go under the chips.
 */
export function ProcessDock({ sessionRef, engineId, projectId }: { sessionRef: SessionRef; engineId: string; projectId: string }) {
  const canCall = useCanCall();
  const { dock } = useProcessDock(engineId, projectId);
  if (!dock.open || !canCall(engineId, RpcMethods.ProcessList.name)) return null;
  return <OpenProcessDock sessionRef={sessionRef} engineId={engineId} projectId={projectId} />;
}

function OpenProcessDock({ sessionRef, engineId, projectId }: { sessionRef: SessionRef; engineId: string; projectId: string }) {
  const connected = useEngine(engineId)?.isConnected ?? false;
  const processes = useClientState().held(engineId, processLists, ProcessScopeRef.of(projectId))?.processes ?? [];
  const { dock, height, update, setHeight } = useProcessDock(engineId, projectId);
  const actions = useProcessActions(engineId, projectId, sessionRef, update);
  return (
    <ProcessesPanel
      engineId={engineId}
      processes={processes}
      selected={shownProcess(processes, dock.selection)}
      enabled={connected}
      webView={actions.webView}
      linkSession={actions.webViewRef}
      height={height}
      onHeight={setHeight}
      onSelect={(processId) => update({ selection: processId })}
      onItem={actions.act}
      onAdd={() => update({ editing: ProcessDraft.create() })}
      onClose={() => update({ open: false })}
    />
  );
}

interface ProcessChipProps {
  readonly process: ProjectProcess;
  readonly shown: boolean;
  readonly enabled: boolean;
  onOpen(): void;
  onToggle(): void;
}

/** The toggle's symbol: the Mac's `.font(.system(size: 8))` (apple/Shared/Processes/ProjectBarView.swift). */
const CHIP_TOGGLE_ICON_SIZE = 8;

/**
 * A process in the bar (apple/Shared/Processes/ProjectBarView.swift): its dot and name (opens it in the dock),
 * on the primary 9 % fill and semibold while it is the one shown, and its 16 × 16 button to start or stop it.
 */
function ProcessChip({ process, shown, enabled, onOpen, onToggle }: ProcessChipProps) {
  const t = useText();
  const view = processStateView(process);
  const alive = ProcessPhase.isAlive(view.phase);
  const toggle = t(alive ? "process_stop" : "process_start");
  return (
    <span className="koe-process-chip" data-process={process.id} data-phase={view.phase} data-shown={shown}>
      <Button variant="plain" size="sm" className="koe-process-chip-open" data-action="open-process" title={t(view.text, ...view.args)} onClick={onOpen}>
        <span className="koe-process-chip-label">
          <ProcessStateDot process={process} />
          <span className="koe-process-chip-name">{process.name}</span>
        </span>
      </Button>
      <Button
        variant="plain"
        size="sm"
        className="koe-process-chip-toggle"
        data-action={alive ? "stop-process" : "start-process"}
        title={toggle}
        aria-label={toggle}
        disabled={!enabled || view.phase === "stopping"}
        onClick={onToggle}
      >
        <Icon name={alive ? "stop.fill" : "play.fill"} size={CHIP_TOGGLE_ICON_SIZE} />
      </Button>
    </span>
  );
}

/**
 * The Mac's `confirmationDialog` before a process goes (apple/Shared/Processes/ProjectProcessesPanel.swift): its
 * question as the title, «Cancelar» and «Eliminar» in red. «Cancelar» has the focus, so Enter never deletes by
 * accident; Escape cancels.
 */
function DeleteProcess({ process, onCancel, onDelete }: { process: ProjectProcess; onCancel(): void; onDelete(): void }) {
  const t = useText();
  const panel = useRef<HTMLDivElement | null>(null);
  // The shared dialog draws its own «Cancelar»: found in the panel when the dialog opens.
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
      ref={panel}
      className="koe-process-delete"
      data-process={process.id}
      title={t("process_delete_confirm", process.name)}
      primary={{ label: t("delete"), destructive: true, onAction: onDelete }}
      cancel={{ onAction: onCancel }}
      initialFocus={cancelButton}
    />
  );
}

/** The Mac's alert when an action did not go (apple/Shared/Processes/ProjectProcessesPanel.swift): «No se pudo completar la acción», why, and «Cerrar». */
function ActionFailed({ message, onClose }: { message: string; onClose(): void }) {
  const t = useText();
  return (
    <Dialog
      open
      role="alertdialog"
      className="koe-process-failed"
      title={t("plan_action_failed")}
      primary={{ label: t("close"), onAction: onClose }}
    >
      {message}
    </Dialog>
  );
}

/** The contribution to the slot `session.dock`, between the session's content and the project bar. */
export const processDockSlot = slot("session.dock", {
  id: "processes",
  order: PROCESS_CHIPS_ORDER,
  render: ({ ref, engineId, projectId }) => <ProcessDock key={`${engineId}/${projectId}`} sessionRef={ref} engineId={engineId} projectId={projectId} />,
});

/** The contribution to the slot `session.projectBar`. */
export const processChipsSlot = slot("session.projectBar", {
  id: "processes",
  order: PROCESS_CHIPS_ORDER,
  render: ({ engineId, projectId }) => <ProcessBar key={`${engineId}/${projectId}`} engineId={engineId} projectId={projectId} />,
});
