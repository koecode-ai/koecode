/*
 * @koe/testing/real: the harness of real engines for the tests in Node. `startEngines(n)` over
 * scripts/real-engines.sh: N `koecode serve` built from ../engine, with the fake `claude`.
 */

export {
  type PairWindow,
  REAL_ENGINES_SCRIPT,
  type RealEngine,
  type RealEngines,
  type StartEnginesOptions,
  startEngines,
  withHosts,
} from "./startEngines";
export { CuttableTransport } from "./CuttableTransport";
