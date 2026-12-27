/*
 * The «Añadir motor» dialog: paste the link `koecode pair` shows on the other computer, or type its address and the
 * PIN. Its entry is in the sidebar's foot and in the Motores section; both open the same flow, the one dialog.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import { Button, CodeInput, Dialog, FormGroup, FormRow, IconButton, Notice, Spinner, TextField, useApp, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { useEngineServices } from "../services";
import { DEFAULT_ENGINE_PORT, PAIRING_PORTS, type PairingStep, PairingViewModel, enginePairer } from "./PairingViewModel";
import { PAIRING_ACTION_LABELS, SeveralEnginesArePro, pairingErrorText } from "./pairingErrors";
import { browseEngines, type NearbyEngine } from "./discovery";
import "./pairing.css";

/** Where the PIN way starts when the dialog opens to pair a known engine again: its first address and its port. */
export interface AddEnginePrefill {
  readonly host: string;
  readonly port: number;
}

const open = new StateValue(false);
const prefilled = new StateValue<AddEnginePrefill | null>(null);

/** Whether the «Añadir motor» dialog is open. */
export const addEngineOpen: ReadonlyState<boolean> = open;

/**
 * Opens the «Añadir motor» dialog (the sidebar's entry, the Motores section's). With `prefill` («Volver a
 * emparejar»), the address and port of the PIN way are already filled in.
 */
export function openAddEngine(prefill: AddEnginePrefill | null = null): void {
  prefilled.set(prefill);
  open.set(true);
}

/** Closes it; what was under way is dropped. */
export function closeAddEngine(): void {
  open.set(false);
  prefilled.set(null);
}

/** Paints the dialog while it is open. The window watches for requests even with its sidebar collapsed. */
export function AddEngineDialogHost(): ReactNode {
  const isOpen = useStateValue(open);
  const prefill = useStateValue(prefilled);
  return isOpen ? <AddEngineDialog onClose={closeAddEngine} prefill={prefill} /> : null;
}


/** The sidebar's entry: a button that opens the dialog, and the dialog. */
export function AddEngineButton(): ReactNode {
  const t = useText();
  return (
    <>
      <IconButton icon="plus" label={t("add_mac")} className="koe-add-engine-button" onClick={() => openAddEngine()} />
      <AddEngineDialogHost />
    </>
  );
}

/**
 * The dialog: each step is the shared `Dialog` with its own title and footer. Cancel and Escape close it, dropping
 * what was under way; Enter runs the step's default action while it is enabled.
 */
export function AddEngineDialog({ onClose, prefill = null }: { onClose(): void; prefill?: AddEnginePrefill | null }): ReactNode {
  const t = useText();
  const services = useEngineServices();
  const model = useMemo(() => (services === null ? null : new PairingViewModel(enginePairer(services.pairing), services.logger)), [services]);
  useEffect(() => () => model?.dispose(), [model]);

  if (model === null) {
    return (
      <Dialog open title={t("add_mac")} className="koe-add-engine" data-step="unavailable" cancel={{ label: t("close"), onAction: onClose }}>
        {t("add_engine_unavailable")}
      </Dialog>
    );
  }
  return <PairingSteps model={model} several={services?.registry.several ?? null} onClose={onClose} prefill={prefill} />;
}

function PairingSteps({
  model,
  several,
  onClose,
  prefill,
}: {
  model: PairingViewModel;
  several: ReadonlyState<boolean> | null;
  onClose(): void;
  prefill: AddEnginePrefill | null;
}): ReactNode {
  const step = useStateValue(model.step);
  const allowed = useStateValue(several ?? ALWAYS);
  // Without Pro no other engine is paired: the dialog says so at once, and so does a pairing the registry refused.
  if (!allowed || (step.kind === "failed" && step.error.message === SEVERAL_ENGINES_ARE_PRO)) return <SeveralEnginesRefusal onClose={onClose} />;
  switch (step.kind) {
    case "choose":
      return <Choose model={model} onClose={onClose} prefill={prefill} />;
    case "confirm_link":
      return <ConfirmLink step={step} model={model} onClose={onClose} />;
    case "linking":
    case "connecting":
      return <Working step={step} onClose={onClose} />;
    case "enter_pin":
      return <EnterPin step={step} model={model} onClose={onClose} />;
    case "paired":
      return <Paired step={step} onClose={onClose} />;
    case "failed":
      return <Failed step={step} model={model} onClose={onClose} />;
  }
}

const ALWAYS: ReadonlyState<boolean> = new StateValue(true);
const SEVERAL_ENGINES_ARE_PRO = pairingErrorText(new SeveralEnginesArePro(), true).message;

/**
 * Refuse before opening discovery or reading a link. */
function SeveralEnginesRefusal({ onClose }: { onClose(): void }): ReactNode {
  const t = useText();
  const app = useApp();
  const toAccount = (): void => {
    onClose();
    app.navigate({ kind: "settings", category: "account" });
  };
  return (
    <Dialog open title={t("engine_card_window_one")} className="koe-add-engine" data-step="needs_pro"
      cancelPlacement="leading" cancel={{ onAction: onClose }}
      footerStart={<Button onClick={toAccount}>{t("pairing_several_engines_sign_in")}</Button>}
      primary={{ label: t("buying_get_pro"), onAction: toAccount }}>
      {t("pairing_error_several_engines_pro_mac")}
    </Dialog>
  );
}

function parseAddress(input: string): AddEnginePrefill | null {
  const value = input.trim();
  const match = /^(?:\[([^\[\]\s]+)\]|([^:\[\]\s/]+))(?::(\d+))?$/.exec(value);
  // A bare IPv6 literal uses the default port. Brackets disambiguate a port.
  if (!match) return /^[a-f\d:.]+(?:%[\w.-]+)?$/i.test(value) && value.split(":").length > 2
    ? { host: value, port: DEFAULT_ENGINE_PORT } : null;
  const port = match[3] ? Number(match[3]) : DEFAULT_ENGINE_PORT;
  return port >= PAIRING_PORTS.min && port <= PAIRING_PORTS.max ? { host: match[1] ?? match[2]!, port } : null;
}

type StepProps = { model: PairingViewModel; onClose(): void; prefill: AddEnginePrefill | null };

function Choose(props: StepProps): ReactNode {
  const [manual, setManual] = useState(props.prefill !== null);
  return manual ? <ByAddress {...props} /> : <Nearby {...props} manual={() => setManual(true)} />;
}

function ByAddress({ model, prefill, onClose }: StepProps) {
  const t = useText();
  const [input, setInput] = useState(prefill ? (prefill.host.includes(":") ? "[" + prefill.host + "]" : prefill.host) + ":" + prefill.port : "");
  const address = parseAddress(input);
  const invalid = !!input && !address;
  return (
    <Dialog open title={t("engine_card_window_address")} className="koe-add-engine" data-step="address"
      primary={{ label: t("engine_card_window_continue"), disabled: !address, onAction: () => address && model.connectForPin(address.host, address.port) }}
      cancel={{ onAction: onClose }}>
      <div className="koe-add-engine-body">
        <p className="koe-add-engine-message">{t("engine_card_window_address_help")}</p>
        <FormGroup>
          <FormRow label={t("engines_add_address")} detail={t(invalid ? "engine_card_window_address_invalid" : "engine_card_window_address_hint")}>
            <TextField name="host" autoComplete="off" spellCheck={false} placeholder={t("add_engine_host_placeholder")}
              invalid={invalid} value={input} onChange={setInput} />
          </FormRow>
        </FormGroup>
      </div>
    </Dialog>
  );
}

function Nearby({ model, onClose, manual }: StepProps & { manual(): void }) {
  const t = useText();
  const [nearby, setNearby] = useState<NearbyEngine[] | null>([]);
  const [waiting, setWaiting] = useState(true);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const stop = browseEngines(setNearby);
    const timer = setTimeout(() => setWaiting(false), 2500);
    return () => { clearTimeout(timer); stop(); };
  }, []);
  const paste = (link: string) => {
    if (link.trim()) model.pasteLink(link);
    else setFailed(true);
  };
  const read = async () => {
    try { paste(await navigator.clipboard.readText()); }
    catch { setFailed(true); }
  };
  return (
    <Dialog open title={t("add_mac")} className="koe-add-engine" data-step="choose" cancel={{ onAction: onClose }}
      onPaste={event => { event.preventDefault(); paste(event.clipboardData.getData("text/plain")); }}>
      <div className="koe-add-engine-body">
        <p className="koe-add-engine-message">{t("engine_card_window_help")}</p>
        <FormGroup title={t("engine_card_window_alternatives")}>
          <FormRow label={t("welcome_connect_paste")}
            value={<Button onClick={read}>{t("edit_paste")}</Button>} />
          <FormRow label={t("engine_card_window_address")} data-action="manual" onNavigate={manual} />
        </FormGroup>
        {failed && <Notice tone="error">{t("engine_card_window_paste_fail")}</Notice>}
        <FormGroup title={<span className="koe-add-engine-status">{t("engine_card_window_network")} {nearby && <Spinner />}</span>}>
          {nearby === null ? <FormRow label={t("pairing_discovery_off")} /> : nearby.length ? nearby.map(engine => (
            <FormRow key={engine.name} icon="laptopcomputer" label={engine.name} value={
              <Button onClick={() => model.connectForPin(engine.hosts, engine.port)}>{t("engine_card_window_confirm")}</Button>
            } />
          )) : waiting ? <FormRow role="status" label={t("engine_card_window_search")} />
            : <FormRow role="status" label={t("engine_card_window_empty")} detail={t("engine_card_window_empty_help")} />}
        </FormGroup>
      </div>
    </Dialog>
  );
}

function EngineFacts({ host, port, fingerprint }: { host: string | null; port: number; fingerprint: string }): ReactNode {
  const t = useText();
  const address =
    host === null ? (
      <span className="koe-add-engine-address" data-remote-access="tailcat">
        {t("engines_remote_access")}
      </span>
    ) : (
      <span className="koe-add-engine-address">{`${host}:${port}`}</span>
    );
  return (
    <FormGroup>
      <FormRow label={t("engines_add_address")} value={address} />
      <FormRow label={t("engines_add_fingerprint")} value={<code className="koe-add-engine-fingerprint">{fingerprint}</code>} />
    </FormGroup>
  );
}

function ConfirmLink({ step, model, onClose }: { step: Extract<PairingStep, { kind: "confirm_link" }>; model: PairingViewModel; onClose(): void }): ReactNode {
  const t = useText();
  return (
    <Dialog
      open
      title={step.name === null ? t("engine_card_window_unnamed") : t("add_engine_confirm_title", step.name)}
      className="koe-add-engine"
      data-step="confirm_link"
      primary={{ label: t("engine_card_window_confirm"), onAction: () => model.confirmLink() }}
      cancel={{ onAction: onClose }}
    >
      <div className="koe-add-engine-body">
        <EngineFacts host={step.host} port={step.port} fingerprint={step.fingerprint} />
        {step.known ? <p className="koe-add-engine-hint">{t("add_engine_known_hint")}</p> : null}
        <p className="koe-add-engine-hint">{t("add_engine_confirm_hint")}</p>
      </div>
    </Dialog>
  );
}

function Working({ step, onClose }: { step: Extract<PairingStep, { kind: "linking" | "connecting" }>; onClose(): void }): ReactNode {
  const t = useText();
  const text = t("connecting");
  return (
    <Dialog open title={t("add_mac")} className="koe-add-engine" data-step={step.kind} cancel={{ onAction: onClose }}>
      <p className="koe-add-engine-status" role="status">
        <Spinner />
        <span>{text}</span>
      </p>
    </Dialog>
  );
}

function EnterPin({ step, model, onClose }: { step: Extract<PairingStep, { kind: "enter_pin" }>; model: PairingViewModel; onClose(): void }): ReactNode {
  const t = useText();
  return (
    <Dialog open title={t("engine_card_window_with", step.engineName)} className="koe-add-engine" data-step="enter_pin"
      primary={step.alreadyPaired ? { label: t("add_engine_add"), disabled: step.claiming, onAction: () => model.claim("") } : undefined}
      cancel={{ onAction: onClose }}>
      <div className="koe-add-engine-body">
        {step.alreadyPaired ? <p className="koe-add-engine-message">{t("add_engine_already_paired")}</p> : <>
          <p className="koe-add-engine-message">{t("engine_card_window_code")}</p>
          <CodeInput key={step.wrongPin ? "retry" : "pin"} length={6} label={t("add_engine_pin_field")}
            autoFocus disabled={step.claiming} invalid={step.wrongPin} onComplete={code => model.claim(code)} />
          {step.wrongPin && <Notice tone="error">{t("engine_card_window_wrong")}</Notice>}
        </>}
        {step.claiming ? (
          <p className="koe-add-engine-status" role="status">
            <Spinner />
            <span>{t("add_engine_checking")}</span>
          </p>
        ) : null}
      </div>
    </Dialog>
  );
}

function Paired({ step, onClose }: { step: Extract<PairingStep, { kind: "paired" }>; onClose(): void }): ReactNode {
  const t = useText();
  const app = useApp();
  const name = step.name ?? t("engine_of_this_computer");
  const [title, message] = step.own
    ? [t("add_engine_own_title"), t("add_engine_own_message")]
    : step.known
      ? [t("add_engine_known_title", name), t("add_engine_known_message")]
      : [t("add_engine_paired_title", name), t("add_engine_paired_message")];
  return (
    <Dialog
      open
      title={title}
      className="koe-add-engine"
      data-step="paired"
      primary={{ label: t("done"), onAction: onClose }}
      cancel={{ buttonless: true, onAction: onClose }}
      footerStart={
        <Button
          data-action="show-engines"
          onClick={() => {
            onClose();
            app.navigate({ kind: "settings", category: "engines", engineId: step.engineId });
          }}
        >
          {t("add_engine_show_engines")}
        </Button>
      }
    >
      <p className="koe-add-engine-message" role="status">
        {message}
      </p>
    </Dialog>
  );
}

function Failed({ step, model, onClose }: { step: Extract<PairingStep, { kind: "failed" }>; model: PairingViewModel; onClose(): void }): ReactNode {
  const t = useText();
  const { message, action } = step.error;
  return (
    <Dialog
      open
      title={t("engine_card_window_failed")}
      className="koe-add-engine"
      data-step="failed"
      primary={{ label: t(PAIRING_ACTION_LABELS[action]), onAction: () => (action === "dismiss" ? onClose() : model.act(action)) }}
      cancel={{ buttonless: action === "dismiss", onAction: onClose }}
    >
      <Notice tone="error" data-error={message}>
        {t(message)}
      </Notice>
    </Dialog>
  );
}
