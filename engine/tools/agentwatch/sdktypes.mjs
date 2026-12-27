// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Reads the types of the Claude Code SDK that the engine depends on from
// its declaration file, with the TypeScript compiler, and prints them as
// JSON: HOOK_EVENTS, each variant of HookInput and of SDKMessage with its
// discriminants and fields (name, ? when optional, and type).
//
//   node sdktypes.mjs <typescript package folder> <sdk.d.ts>
import { createRequire } from "node:module";

const [tsDir, dts] = process.argv.slice(2);
if (!tsDir || !dts) {
  console.error("usage: node sdktypes.mjs <typescript package folder> <sdk.d.ts>");
  process.exit(2);
}
const ts = createRequire(import.meta.url)(tsDir);

const program = ts.createProgram([dts], {
  noEmit: true,
  skipLibCheck: true,
  strict: true,
  target: ts.ScriptTarget.ES2022,
  module: ts.ModuleKind.ESNext,
  moduleResolution: ts.ModuleResolutionKind.Bundler,
  types: [],
});
const checker = program.getTypeChecker();
const source = program.getSourceFile(dts);
if (!source) {
  console.error(`sdktypes: cannot read ${dts}`);
  process.exit(1);
}
const exported = new Map(
  checker.getExportsOfModule(checker.getSymbolAtLocation(source)).map((s) => [s.name, s]),
);

function symbol(name) {
  const s = exported.get(name);
  if (!s) throw new Error(`sdk.d.ts exports no ${name}`);
  return s.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(s) : s;
}

const flags = ts.TypeFormatFlags.NoTruncation;

// The literal values of a property's type, "" when it is not literal.
function literal(type) {
  const parts = type.isUnion() ? type.types : [type];
  const values = parts.filter((t) => t.isStringLiteral()).map((t) => t.value);
  return values.length === parts.length ? values.sort().join("|") : "";
}

// The variants of a union type alias: name, discriminants and fields.
function variants(name, discriminants) {
  const type = checker.getDeclaredTypeOfSymbol(symbol(name));
  const members = type.isUnion() ? type.types : [type];
  const out = {};
  for (const t of members) {
    const vname = t.aliasSymbol?.name ?? t.symbol?.name ?? checker.typeToString(t, undefined, flags);
    const v = { fields: [] };
    for (const p of checker.getPropertiesOfType(t)) {
      const pt = checker.getTypeOfSymbol(p);
      const optional = (p.flags & ts.SymbolFlags.Optional) !== 0;
      if (discriminants.includes(p.name)) {
        const lit = literal(pt);
        if (lit) v[p.name] = lit;
      }
      v.fields.push(`${p.name}${optional ? "?" : ""}: ${checker.typeToString(pt, undefined, flags)}`);
    }
    v.fields.sort();
    out[vname] = v;
  }
  return out;
}

const hookEventsType = checker.getTypeOfSymbol(symbol("HOOK_EVENTS"));
const hookEvents = checker
  .getTypeArguments(hookEventsType)
  .map((t) => (t.isStringLiteral() ? t.value : checker.typeToString(t)));

process.stdout.write(
  JSON.stringify({
    hookEvents,
    hookInputs: variants("HookInput", ["hook_event_name"]),
    messages: variants("SDKMessage", ["type", "subtype"]),
  }),
);
