// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { defineConfig } from "vitest/config";

// With KOECODE_BUILD_DIR (scripts/check-schema.sh), the caches go outside the
// source tree, like the Swift and Kotlin build outputs.
const buildDir = process.env["KOECODE_BUILD_DIR"] || process.env["KOE_BUILD_DIR"];

export default defineConfig({
  ...(buildDir ? { cacheDir: `${buildDir}/koewire-ts/vite` } : {}),
  test: {
    include: ["test/**/*.test.ts"],
    environment: "node",
  },
});
