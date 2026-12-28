/**
 * Two dotted numeric versions (`2.3.0`, `v2.3.1`, `1.0.0-beta.1` as `1.0.0`) compared part by part, a missing part
 * as zero; null when either is not one (`dev`, `1..3`).
 */
export function compareVersions(a: string, b: string): number | null {
  const pa = numbers(a);
  const pb = numbers(b);
  if (pa === null || pb === null) return null;
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const diff = (pa[i] ?? 0) - (pb[i] ?? 0);
    if (diff !== 0) return diff;
  }
  return 0;
}

/**
 * Whether the running engine should restart into the one the app carries (the Mac's `EngineVersions.isEngine`):
 * equal versions compare builds; two plain dotted versions (`2.3.0`, `v2.3.1`), by their numbers; anything that does not
 * order (`dev`, a `git describe` suffix) and differs, yes, since what the unit runs is always the app's engine.
 */
export function isEngineOlderThan(engine: string, bundle: string, runningBuild = 0, bundleBuild = 0): boolean {
  const e = engine.trim();
  const b = bundle.trim();
  if (e === b) return runningBuild < bundleBuild;
  if (SUFFIX.test(e) || SUFFIX.test(b)) return true;
  const order = compareVersions(e, b);
  return order === null || order < 0 || (order === 0 && runningBuild < bundleBuild);
}

/** A pre-release or build suffix (`-beta.1`, `-4-gabc`, `+meta`). */
const SUFFIX = /[-+]/;

/** `2.3.0`, `v2.3.0` or `2.3.0-beta.1` as its numbers; null for anything else. */
function numbers(version: string): number[] | null {
  const trimmed = version.trim();
  const text = (trimmed.startsWith("v") ? trimmed.slice(1) : trimmed).split(SUFFIX)[0] ?? "";
  const parts = text.split(".");
  return parts.every((part) => /^[0-9]+$/.test(part)) ? parts.map(Number) : null;
}
