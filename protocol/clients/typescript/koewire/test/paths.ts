// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/** The schema folder, schema/koewire of the daemon module, from this package. */
export const schemaDir = resolve(dirname(fileURLToPath(import.meta.url)), "../../../../schema/koewire");

/** The reference frames: `<type>[@<variant>].json` and `.msgpack`. */
export const fixturesDir = join(schemaDir, "fixtures");

/** The bytes of a fixture file. */
export function fixtureBytes(name: string): Uint8Array {
  return new Uint8Array(readFileSync(join(fixturesDir, name)));
}
