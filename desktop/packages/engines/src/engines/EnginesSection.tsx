import { ConnectionExplanation, pairAgain } from "./EngineOfflineExplanation";
import { connectionPath } from "./connectionNotice";
import type { Presentation, PathHistory } from "@koe/state";
import { DevicesSection } from "../devices/DevicesSection";
import { directSnapshot, type Endpoint, type EngineEntry, type EngineId, type EngineRegistry, type HostState, type PairedEngine, type ReadonlyState, StateValue } from "@koe/koewire-client";
import {
  Button,
  StatusDot,
  engineTint,
  Spinner,
  TextField,
  Dialog,
  FormFooter,
  FormGroup,
  FormRow,
  Notice,
  enginePage,
  Slot,
  useApp,
  useEngine,
  useNavigation,
  useStateValue,
} from "@koe/shell";
import { type Translate, useText } from "@koe/texts";
import { type ReactNode, useCallback, useEffect, useState } from "react";
import { EngineInfo, useDate, useEngineRestart } from "../engine/EngineSettingsSection";
import { type IdentityStatus, identityWarning } from "../identity";
import { Connections } from "../engine/Connections";
import { openAddEngine } from "../pairing/AddEngineDialog";
import { type EngineServices, useEngineServices } from "../services";
import { EngineRename } from "./EngineRename";
import { type ForgottenEngine, removeEngine } from "./EngineList";
import "./engines.css";

const NO_STATE: ReadonlyState<HostState | undefined> = new StateValue<HostState | undefined>(undefined);

/** An engine about to be removed: one of the registry, or one that already forgot this computer. */
interface Removal {
  readonly engine: PairedEngine;
  readonly forgotten: boolean;
}

/** The engine a page is about: one of the registry shown, one kept out of view without Pro, or one that forgot this computer. */
type PageEngine =
  | { readonly kind: "entry"; readonly entry: EngineEntry }
  | { readonly kind: "hidden"; readonly engine: PairedEngine }
  | { readonly kind: "forgotten"; readonly engine: ForgottenEngine };

export function EnginesSection(): ReactNode {
  const t = useText();
  const services = useEngineServices();
  if (services === null) return <FormFooter>{t("engines_unavailable")}</FormFooter>;
  return <EnginesSettings services={services} />;
}

function EnginesSettings({ services }: { services: EngineServices }): ReactNode {
  const t = useText();
  const app = useApp();
  const navigation = useNavigation();
  const entries = useStateValue(services.registry.shown);
  const hidden = useStateValue(services.registry.hidden);
  const forgotten = useStateValue(services.forgotten.shown);
  const [identity, setIdentity] = useState<IdentityStatus | null>(null);
  const [removal, setRemoval] = useState<Removal | null>(null);
  /** The name of an engine removed without it taking `device.unpair`: it still has this computer as a device. */
  const [stillPaired, setStillPaired] = useState<string | null>(null);

  const readIdentity = useCallback(async (): Promise<void> => {
    try {
      setIdentity(await services.identity());
    } catch (e) {
      services.logger("engines_identity_status_failed", { error: String(e) });
    }
  }, [services]);
  useEffect(() => {
    void readIdentity();
  }, [readIdentity]);

  // The user's «try again» once the keyring is unlocked or back: read it again and every remote engine tries now.
  const retryIdentity = (): void => {
    void readIdentity();
    for (const engine of services.registry.engines) services.connections.get(engine.id)?.connect();
  };

  const replaceIdentity = async (): Promise<void> => {
    try {
      await services.replaceLostIdentity();
    } catch (e) {
      services.logger("engines_identity_not_replaced", { error: String(e) });
    }
    retryIdentity();
  };

  const pageId = enginePage(navigation) ?? null;
  const page = pageEngine(pageId, entries, hidden, forgotten);
  // The engine of the page left the registry (removed) and is not a forgotten one: the page goes, back to what was under it.
  useEffect(() => {
    if (pageId !== null && page === null) app.navigation.back();
  }, [app, pageId, page]);

  const warning = identityWarning(identity);
  return (
    <>
      {warning === null ? null : (
        <Notice
          tone="warning"
          role="alert"
          data-warning={warning}
          actions={
            warning === "engines_identity_in_file" ? null : (
              <>
                <Button size="sm" onClick={retryIdentity}>
                  {t("retry")}
                </Button>
                {warning === "engines_identity_lost" && (
                  <Button size="sm" data-action="replace-identity" onClick={() => void replaceIdentity()}>
                    {t("engines_identity_replace")}
                  </Button>
                )}
              </>
            )
          }
        >
          {t(warning)}
        </Notice>
      )}
      {stillPaired === null ? null : (
        <Notice
          tone="info"
          role="status"
          actions={
            <Button size="sm" onClick={() => setStillPaired(null)}>
              {t("close")}
            </Button>
          }
        >
          {t("engines_removed_still_paired", stillPaired)}
        </Notice>
      )}
      {page === null ? (
        <EngineListCard services={services} entries={entries} hidden={hidden} forgotten={forgotten} />
      ) : (
        <EnginePage key={pageId} services={services} page={page} onRemove={(engine, isForgotten) => setRemoval({ engine, forgotten: isForgotten })} />
      )}
      {removal === null ? null : (
        <RemoveEngineDialog
          removal={removal}
          services={services}
          onClose={(told) => {
            setRemoval(null);
            if (told === false) setStillPaired(removal.engine.name);
          }}
        />
      )}
    </>
  );
}

function pageEngine(id: EngineId | null, entries: readonly EngineEntry[], hidden: readonly PairedEngine[], forgotten: readonly ForgottenEngine[]): PageEngine | null {
  if (id === null) return null;
  const entry = entries.find((each) => each.id === id);
  if (entry !== undefined) return { kind: "entry", entry };
  const kept = hidden.find((each) => each.id === id);
  if (kept !== undefined) return { kind: "hidden", engine: kept };
  const engine = forgotten.find((each) => each.id === id);
  return engine === undefined ? null : { kind: "forgotten", engine };
}

// ---------------------------------------------------------------------------------------------------- the list

/** «Motores»: one row per engine, the own one first, then the hidden and the forgotten ones; «Añadir motor» as the card's last row. */
function EngineListCard({
  services,
  entries,
  hidden,
  forgotten,
}: {
  services: EngineServices;
  entries: readonly EngineEntry[];
  hidden: readonly PairedEngine[];
  forgotten: readonly ForgottenEngine[];
}): ReactNode {
  const t = useText();
  const several = useStateValue(services.registry.several);
  return (
    <FormGroup title={t("engine_card_list")} icon="server.rack" footer={t(several ? "engine_card_auto" : "engine_card_free")} data-engines="list">
      {entries.map((entry) => (
        <EngineRow key={entry.id} entry={entry} />
      ))}
      {hidden.map((engine) => (
        <HiddenRow key={`hidden/${engine.id}`} engine={engine} />
      ))}
      {forgotten.map((engine) => (
        <ForgottenRow key={`forgotten/${engine.id}`} engine={engine} />
      ))}
      <div className="koe-engine-actions">
        <Button icon="plus" data-action="add-engine" onClick={() => openAddEngine()}>
          {t("engines_add")}
        </Button>
      </div>
    </FormGroup>
  );
}

/** An engine's name, then its state in its colour (connected green, forgotten red, others secondary). */
function EngineStatus({ state, text }: { state: string; text: string }) {
  return <span className="koe-engine-state" data-state={state}>
    <StatusDot state={state === "connected" ? "running" : "stopped"} />{text}
  </span>;
}

function iconStyle(entry: EngineEntry) {
  return { "--engine-tint": engineTint({ color: entry.color }) } as React.CSSProperties;
}

function addressWithPort({ host, port }: Endpoint): string {
  return host.includes(":") ? `[${host}]:${port}` : `${host}:${port}`;
}

function routeLine(engine: PairedEngine): ReactNode {
  const first = directSnapshot(engine.routes)[0];
  return first ? <span className="koe-engine-route" data-route="host">{addressWithPort(first)}</span> : null;
}

function statusText(state: Presentation["state"], t: Translate) {
  return t(state === "failed" ? "engine_offline" : state);
}

function entryName(entry: EngineEntry, t: Translate): string {
  return entry.kind === "own" ? (entry.name ?? t("engines_this_computer")) : entry.name;
}

function EngineRow({ entry }: { entry: EngineEntry }): ReactNode {
  const t = useText();
  const app = useApp();
  const name = entryName(entry, t);
  const view = useEngine(entry.id);
  const presentation = view?.snapshot.presentation;
  const phase = presentation?.state ?? "connecting";
  const old = presentation?.state === "failed" && presentation.key === "update_engine";
  const line =
    entry.kind === "own" ? (
      <span className="koe-engine-route" data-route="own">
        {t("engine_of_this_computer")}
      </span>
    ) : (
      routeLine(entry)
    );
  return (
    <FormRow
      icon="cpu"
      style={iconStyle(entry)}
      label={<>{name}{old && <span data-old-engine=""> · {t("engine_card_old")}</span>}</>}
      value={<EngineStatus state={phase} text={statusText(phase, t)} />}
      detail={line}
      onNavigate={() => app.navigation.openEnginePage(entry.id)}
      aria-label={name}
      data-engine-id={entry.id}
      data-kind={entry.kind}
    />
  );
}

/** An engine kept out of view without Pro: «Needs Pro», never connected; its page says why. */
function HiddenRow({ engine }: { engine: PairedEngine }): ReactNode {
  const t = useText();
  const app = useApp();
  return (
    <FormRow
      icon="cpu"
      label={engine.name}
      style={iconStyle(engine)}
      value={<EngineStatus state="needs_pro" text={t("engines_state_needs_pro")} />}
      detail={routeLine(engine)}
      onNavigate={() => app.navigation.openEnginePage(engine.id)}
      aria-label={engine.name}
      data-engine-id={engine.id}
      data-kind="hidden"
    />
  );
}

function ForgottenRow({ engine }: { engine: PairedEngine }): ReactNode {
  const t = useText();
  const app = useApp();
  return (
    <FormRow
      icon="cpu"
      label={engine.name}
      style={iconStyle(engine)}
      value={<EngineStatus state="forgotten" text={t("engines_state_forgotten")} />}
      detail={routeLine(engine)}
      onNavigate={() => app.navigation.openEnginePage(engine.id)}
      aria-label={engine.name}
      data-engine-id={engine.id}
      data-kind="forgotten"
    />
  );
}

// ---------------------------------------------------------------------------------------------------- the page

function EnginePage({ services, page, onRemove }: { services: EngineServices; page: PageEngine; onRemove(engine: PairedEngine, forgotten: boolean): void }): ReactNode {
  const connections = useStateValue(services.connections.connections);
  const id = page.kind === "entry" ? page.entry.id : page.engine.id;
  const connection = page.kind === "entry" ? connections.get(id) : undefined;
  const state = useStateValue(connection?.state ?? NO_STATE);
  if (page.kind === "forgotten") return <ForgottenPage engine={page.engine} onRemove={() => onRemove(page.engine, true)} />;
  if (page.kind === "hidden") return <HiddenPage engine={page.engine} onRemove={() => onRemove(page.engine, false)} />;
  const entry = page.entry;
  return entry.kind === "own" ? (
    <OwnPage entry={entry} registry={services.registry} />
  ) : (
    <RemotePage engine={entry} registry={services.registry} state={state} onRemove={() => onRemove(entry, false)} />
  );
}


function Unlink({ onRemove }: { onRemove(): void }) {
  const t = useText();
  return <FormGroup><div className="koe-engine-actions">
    <Button variant="link" className="koe-engine-unlink" data-action="remove" onClick={onRemove}>{t("engine_card_unlink")}</Button>
  </div></FormGroup>;
}

function OwnPage({ entry, registry }: { entry: EngineEntry; registry: EngineRegistry }): ReactNode {
  const t = useText();
  const settings = useApp().client.store(entry.id)?.settings;
  const restart = useEngineRestart(entry.id);
  const name = entryName(entry, t);
  return (
    <div className="koe-engine-page" data-engine-id={entry.id} data-kind="own">
      <Diagnostics id={entry.id} name={name} />
      <EngineInfo engineId={entry.id} name={<EngineRename engineId={entry.id} name={name} registry={registry} />}>
        <Slot id="settings.ownEngine" ctx={{}} />
        {restart.button && <div className="koe-engine-actions">{restart.button}</div>}
        {restart.aftermath}
      </EngineInfo>
      {settings && <Connections settings={settings} />}
      <DevicesSection />
    </div>
  );
}

function RemotePage({
  engine,
  registry,
  state,
  onRemove,
}: {
  engine: PairedEngine;
  registry: EngineRegistry;
  state: HostState | undefined;
  onRemove(): void;
}): ReactNode {
  const t = useText();
  const restart = useEngineRestart(engine.id);
  const settings = useApp().client.store(engine.id)?.settings;
  const connected = state?.kind === "connected";
  return (
    <div className="koe-engine-page" data-engine-id={engine.id} data-kind="remote" data-connected={connected}>
      <Diagnostics id={engine.id} name={engine.name} />
      {connected ? (
        <>
          <EngineInfo engineId={engine.id} pin={engine.spkiPin}
            name={<EngineRename engineId={engine.id} name={engine.name} registry={registry} />}>
            {restart.button && <div className="koe-engine-actions">{restart.button}</div>}
            {restart.aftermath}
          </EngineInfo>
          {settings && <Connections settings={settings} route={state.transport} os={state.info.engine.os} />}
        </>
      ) : <DeviceAddress key={JSON.stringify(engine.routes.app)} engine={engine} registry={registry} />}
      {!connected && <div className="koe-engine-actions">
        <Button data-action="pair-again" onClick={() => pairAgain(engine)}>{t("engine_card_pair")}</Button>
      </div>}
      <Unlink onRemove={onRemove} />
    </div>
  );
}

/** The page of an engine kept out of view without Pro: what is kept of it, why it is not used, and the way to Pro or out. */
function HiddenPage({ engine, onRemove }: { engine: PairedEngine; onRemove(): void }): ReactNode {
  const t = useText();
  const app = useApp();
  const date = useDate();
  return (
    <div className="koe-engine-page" data-engine-id={engine.id} data-kind="hidden">
      <FormGroup title={t("engine")} icon="cpu" footer={t("engines_needs_pro_hint")}>
        <FormRow label={t("engine_settings_name")} value={engine.name} />
        <FormRow label={t("status")} value={<EngineStatus state="needs_pro" text={t("engines_state_needs_pro")} />} />
        <FormRow label={t("engines_add_address")} value={routeLine(engine) ?? t("engines_remote_access")} />
        <FormRow label={t("engine_page_last_connected")} value={engine.lastConnectedAt === undefined ? t("engines_never_connected") : date(engine.lastConnectedAt)} />
        <div className="koe-engine-actions">
          <Button data-action="sign-in" onClick={() => app.navigation.openSettings("account")}>{t("engines_needs_pro_sign_in")}</Button>
        </div>
      </FormGroup>
      <Unlink onRemove={onRemove} />
    </div>
  );
}

function ForgottenPage({ engine, onRemove }: { engine: ForgottenEngine; onRemove(): void }): ReactNode {
  const t = useText();
  return (
    <div className="koe-engine-page" data-engine-id={engine.id} data-kind="forgotten">
      <Diagnostics id={engine.id} name={engine.name} forgotten={engine} />
      <FormFooter>{t("engines_forgotten_hint")}</FormFooter>
      <Unlink onRemove={onRemove} />
    </div>
  );
}

function Diagnostics({ id, name, forgotten }: { id: string; name: string; forgotten?: ForgottenEngine }) {
  const t = useText();
  const snapshot = useEngine(id)?.snapshot;
  const store = useApp().client.store(id);
  useEffect(() => { void store?.refreshPath(); }, [store]);
  const history = forgotten ? forgotten.history : snapshot?.history;
  const value = forgotten?.failure ?? snapshot?.presentation ?? { state: "connecting" };
  const phase = value.state;
  return (
    <>
      {phase === "failed" && <ConnectionExplanation engineId={id} name={name} value={value} onEnginePage />}
      {phase !== "connected" && <FormGroup title={t("engine")} icon="cpu" data-group="connection">
        <FormRow label={t("status")} value={
          <span className="koe-engine-state" data-state={phase}>
            {phase === "failed" ? <StatusDot tint="red" /> : <Spinner />}
            {statusText(phase, t)}
          </span>
        } />
        {history && <PathRow history={history} />}
      </FormGroup>}
    </>
  );
}

function PathRow({ history }: { history: PathHistory }) {
  const t = useText();
  const [, tick] = useState(0);
  useEffect(() => {
    if (history.lostAt === undefined) return;
    const timer = setInterval(() => tick(n => n + 1), 1000);
    return () => clearInterval(timer);
  }, [history]);
  const path = connectionPath(history, t)!;
  return <FormRow label={path.title} value={<span data-path="">{path.text}</span>} />;
}

function DeviceAddress({ engine, registry }: { engine: PairedEngine; registry: EngineRegistry }) {
  const t = useText();
  const current = engine.routes.app;
  const [host, setHost] = useState(current?.host ?? "");
  const [port, setPort] = useState(String(current?.port ?? engine.routes.rows[0]?.port ?? engine.port));
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      const address = host.trim() ? { host: host.trim(), port: /^\d+$/.test(port) ? Number(port) : 0 } : null;
      setFailed(!await registry.setAppEndpoint(engine.id, address, engine));
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <FormGroup title={t("engine_page_other_address")} icon="wifi" footer={t("engine_page_addresses_footer")}>
      <div className="koe-engine-actions">
        <TextField aria-label={t("engine_page_other_address")} placeholder={t("engines_add_address_placeholder")} disabled={busy} value={host} onChange={setHost} />
        <TextField aria-label={t("engines_add_port")} disabled={busy || !host.trim()} value={port} onChange={setPort} />
        <Button disabled={busy || (!host.trim() && !current)} onClick={() => void save()}>{t("save")}</Button>
      </div>
      {failed && <Notice tone="warning" role="alert">{t("host_remote_not_saved")}</Notice>}
    </FormGroup>
  );
}

/**
 * Asks before removing an engine, on the shared `Dialog`. One of the registry is told (`device.unpair`) when
 * connected, then closed and removed; `onClose(told)` says whether it was told (null: cancelled, or one that had
 * already forgotten this computer).
 */
export function RemoveEngineDialog({ removal, services, onClose }: { removal: Removal; services: EngineServices; onClose(told: boolean | null): void }): ReactNode {
  const t = useText();
  const [removing, setRemoving] = useState(false);
  const { engine, forgotten } = removal;

  const confirm = async (): Promise<void> => {
    if (forgotten) {
      services.forgotten.dismiss(engine.id);
      onClose(null);
      return;
    }
    setRemoving(true);
    try {
      const { told } = await removeEngine(services.connections, engine.id);
      onClose(told);
    } catch (e) {
      services.logger("engines_remove_failed", { engine_id: engine.id, error: String(e) });
      onClose(false);
    }
  };

  return (
    <Dialog
      open
      title={t("engine_card_unlink_title", engine.name)}
      data-dialog="remove-engine"
      primary={{ label: t("unpair"), destructive: true, disabled: removing, onAction: () => void confirm() }}
      cancel={{ onAction: () => (removing ? undefined : onClose(null)) }}
    >
      <div>{t("engine_card_again")}</div>
      {removing ? (
        <div className="koe-engines-removing" role="status">
          {t("engines_removing")}
        </div>
      ) : null}
    </Dialog>
  );
}

/**
 * Where an engine that no longer recognizes this computer had its group in the sidebar: its name, that it does not
 * recognize this computer, «Volver a emparejar» and «Quitar». Nothing retries it on its own.
 */
export function ForgottenEngineGroups(): ReactNode {
  const services = useEngineServices();
  return services === null ? null : <ForgottenGroups services={services} />;
}

function ForgottenGroups({ services }: { services: EngineServices }): ReactNode {
  const t = useText();
  const forgotten = useStateValue(services.forgotten.shown);
  const [removal, setRemoval] = useState<Removal | null>(null);
  if (forgotten.length === 0) return null;
  return (
    <>
      {forgotten.map((engine) => (
        <section key={engine.id} className="koe-engine-group koe-engine-forgotten" aria-label={engine.name} data-engine-id={engine.id}>
          <header className="koe-engine-header">
            <h2 className="koe-engine-heading">
              <span className="koe-engine-name">{engine.name}</span>
            </h2>
            <StatusDot tint="red" className="koe-engine-dot" />
          </header>
          <ConnectionExplanation engineId={engine.id} name={engine.name} value={engine.failure} />
          <div className="koe-engine-forgotten-actions">
            <Button size="sm" data-action="remove" onClick={() => setRemoval({ engine, forgotten: true })}>
              {t("engine_page_forget_confirm")}
            </Button>
          </div>
        </section>
      ))}
      {removal === null ? null : <RemoveEngineDialog removal={removal} services={services} onClose={() => setRemoval(null)} />}
    </>
  );
}
