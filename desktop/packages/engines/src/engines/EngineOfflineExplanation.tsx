import { directSnapshot, type PairedEngine, type EngineId } from "@koe/koewire-client";
import { Button, Icon, Spinner, engineName, useApp, useEngine } from "@koe/shell";
import type { Presentation } from "@koe/state";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { useEngineServices } from "../services";
import { openAddEngine } from "../pairing/AddEngineDialog";
import { explainConnection } from "./connectionNotice";

/** The same slot serves the title, sidebar and creation screens. */
export function EngineOfflineExplanation({ engineId, ...actions }: { engineId: EngineId; dismiss?(): void }): ReactNode {
  const t = useText();
  const engine = useEngine(engineId);
  return engine && <ConnectionExplanation {...actions} engineId={engineId} name={engineName(engine, t)} value={engine.snapshot.presentation} />;
}

interface ExplanationProps {
  engineId: EngineId;
  name: string;
  value: Presentation;
  onEnginePage?: boolean;
  dismiss?(): void;
}

/** Also usable for a revoked pairing, which no longer has a live EngineStore. */
export function ConnectionExplanation({ engineId, name, value, onEnginePage, dismiss }: ExplanationProps): ReactNode {
  const t = useText();
  const app = useApp();
  const services = useEngineServices();
  const notice = explainConnection(engineId, name, value, t);
  if (!notice) return null;
  const entry = services?.registry.get(engineId) ?? services?.forgotten.shown.value.find(e => e.id === engineId);
  const primary = notice.primary;
  const perform = () => {
    switch (primary?.action) {
      case "retry":
        if (value.state === "failed" && value.key === "local_start_failed") {
          // The boot subscriber applies the supervisor's status to this engine.
          void app.supervisor?.ensure();
        } else {
          services?.connections.get(engineId)?.connect();
        }
        break;
      case "pair_again":
        if (entry?.kind === "remote") {
          dismiss?.();
          pairAgain(entry);
        }
        break;
      case "update_app":
        dismiss?.();
        void services?.openUrl("https://koecode.ai/#download").catch(() => services.logger("open_download_failed", {}));
        break;
    }
  };
  return (
    <section className="koe-engine-explanation" aria-label={notice.label} data-explains={engineId} data-state={value.state} data-recovery={primary?.action}>
      {notice.icon ? <Icon name={notice.icon} size={16} className="koe-engine-explanation-icon" /> : <Spinner />}
      <div className="koe-engine-explanation-body">
        <p className="koe-engine-explanation-state">{notice.title}</p>
        <p className="koe-engine-explanation-name">{name}</p>
        {notice.detail && <p className="koe-engine-explanation-detail">{notice.detail}</p>}
        <p className="koe-engine-explanation-remedy">{notice.advice}</p>
        <div className="koe-engine-explanation-actions">
          {!onEnginePage && (
            <Button size="sm" data-action="engine-details" onClick={() => app.navigation.openEnginePage(engineId)}>
              {notice.secondary.label}
            </Button>
          )}
          {primary && (
            <Button size="sm" variant="primary" data-action={primary.action === "pair_again" ? "pair-again" : primary.action} onClick={perform}>
              {primary.label}
            </Button>
          )}
        </div>
      </div>
    </section>
  );
}

/** «Volver a emparejar»: the same dialog as «Añadir motor», with the engine's first address and port filled in. */
export function pairAgain(engine: PairedEngine): void {
  const first = directSnapshot(engine.routes)[0];
  openAddEngine({ host: first?.host ?? "", port: first?.port ?? engine.port });
}
