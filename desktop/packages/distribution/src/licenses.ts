/*
 * The third-party license list the app shows in «Licencias»: licenses/third-party-licenses.json, which
 * scripts/licenses.ts writes from the lockfiles, the engine's Go modules and the attribution files (and checks in
 * scripts/check.sh). The packages' copyright file (linux/copyright) has the same entries and texts. The list is
 * part of the app's own code, so reading it needs no connection.
 */

export type LicenseOrigin = "engine" | "rust" | "npm" | "go" | "attribution";

export interface LicenseEntry {
  readonly name: string;
  /** "" for the engine, whose version is the app's. */
  readonly version: string;
  /** The SPDX expression, as the package declares it. */
  readonly license: string;
  /** Copyright lines or authors, one per line; "" when unknown. */
  readonly copyright: string;
  readonly attribution?: string;
  readonly origin: LicenseOrigin;
  readonly source: string;
  readonly url?: string;
  readonly delivery?: "bundled" | "downloaded";
  /** Keys of the list's `texts`. */
  readonly texts: readonly string[];
}

export interface LicenseText {
  readonly title: string;
  readonly text: string;
}

export interface LicenseList {
  readonly format: "koe-licenses/1";
  readonly entries: readonly LicenseEntry[];
  readonly texts: Readonly<Record<string, LicenseText>>;
}

export type LicenseLoader = () => Promise<LicenseList>;

/** The app's list: a chunk of its own (it is large), loaded the first time «Licencias» opens. */
export const loadLicenses: LicenseLoader = async () => {
  const module = (await import("../licenses/third-party-licenses.json")) as { default: unknown };
  return module.default as LicenseList;
};
