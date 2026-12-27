import { Distribution, type DistributionApi } from "./distribution";
import { useKeepEngine, useOnMacos } from "./SystemSections";

/** Only Linux reports support for running after logout. */
export function EngineServiceSection({ api = Distribution.current }: { api?: DistributionApi }) {
  const keep = useKeepEngine(api);
  const macos = useOnMacos();
  return keep.applies && !macos ? <>{keep.row}{keep.failure}</> : null;
}
