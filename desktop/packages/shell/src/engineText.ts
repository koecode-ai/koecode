/// <reference path="./engineTextsModule.d.ts" />
import { type Language, useTexts } from "@koe/texts";
import {
  type CatalogTextArgument,
  KoeValue,
  type Text,
  argInt,
  argString,
  argText,
  argTextList,
  catalogTextArguments,
} from "@koecode/koewire";
import { useCallback } from "react";
import { en as generatedEnglish, es as generatedSpanish } from "virtual:koe-engine-texts";

/**
 * The engine's catalog as the renderer reads it: the kind of every argument of every code (generated in koewire
 * from `texts.yaml`), and the template of every code in each language, code → template. Both languages come from
 * the table the build generates from the common catalog (vite/engineTexts.ts, module `virtual:koe-engine-texts`,
 * key `engine_text_<code>`): the English is `texts.yaml`'s, the Spanish `assets/texts/source/engine.es.arb`'s.
 * Tests inject their own.
 */
export interface EngineTextCatalog {
  readonly arguments: ReadonlyMap<string, readonly CatalogTextArgument[]>;
  readonly englishTemplates: ReadonlyMap<string, string>;
  /** Code → Spanish template. */
  readonly spanishTemplates: ReadonlyMap<string, string>;
}

/** The key of a code in the generated table. */
export const ENGINE_TEXT_KEY_PREFIX = "engine_text_";

/** A generated table (`engine_text_<code>` → template) as the renderer reads it: code → template. */
export function engineTemplates(table: Readonly<Record<string, string>>): ReadonlyMap<string, string> {
  const templates = new Map<string, string>();
  for (const [key, template] of Object.entries(table)) {
    if (key.startsWith(ENGINE_TEXT_KEY_PREFIX)) templates.set(key.slice(ENGINE_TEXT_KEY_PREFIX.length), template);
  }
  return templates;
}

export const GENERATED_ENGINE_TEXTS: EngineTextCatalog = {
  arguments: catalogTextArguments,
  englishTemplates: engineTemplates(generatedEnglish),
  spanishTemplates: engineTemplates(generatedSpanish),
};

/** A piece of a template: a literal run or a `{name}` placeholder. */
export type TemplateSegment = { readonly kind: "literal"; readonly text: string } | { readonly kind: "argument"; readonly name: string };

const NAME_CHAR = /^[a-z0-9_]$/;

/**
 * Turns an engine `Text` into the string a person reads, in the app's language (translation of the Mac's
 * `EngineTextRenderer.swift`). A known code whose arguments fit the catalog takes the template of the language,
 * filled by name with each argument formatted by its kind; anything else (an unknown code, a missing or mistyped
 * argument, a template that is missing or malformed, a value out of range) falls back to the engine's English
 * `text`, which is always present. Pure: it never throws.
 */
export class EngineTextRenderer {
  /** Nested texts deeper than this show their own `text` instead of being translated. */
  static readonly maxDepth = 8;
  /** A `text_list` longer than this makes its text fall back to `text`. */
  static readonly maxListItems = 64;
  /** The greatest `time_ms` shown as a date: the last millisecond of year 9999. */
  static readonly maxTimeMs = 253_402_300_799_999;

  readonly catalog: EngineTextCatalog;

  constructor(catalog: EngineTextCatalog = GENERATED_ENGINE_TEXTS) {
    this.catalog = catalog;
  }

  /** `text` in `language`. Never empty when `text.text` is not. */
  render(text: Text, language: Language): string {
    return this.renderAt(text, language, 0);
  }

  /**
   * Like {@link render}, but undefined instead of the English fallback when the code's template does not fit:
   * for callers with a fallback of their own.
   */
  renderTemplate(text: Text, language: Language): string | undefined {
    const filled = this.fill(text, language, 0);
    return filled === undefined || filled === "" ? undefined : filled;
  }

  /**
   * The template split into literal runs and `{name}` placeholders, or undefined when it is malformed: an
   * unclosed `{`, a stray `}`, or a name that is empty or not `[a-z0-9_]`.
   */
  static segments(template: string): TemplateSegment[] | undefined {
    const out: TemplateSegment[] = [];
    let literal = "";
    let name: string | undefined;
    for (const ch of template) {
      if (name !== undefined) {
        if (ch === "}") {
          if (name === "") return undefined;
          out.push({ kind: "argument", name });
          name = undefined;
        } else if (NAME_CHAR.test(ch)) {
          name += ch;
        } else {
          return undefined;
        }
      } else if (ch === "{") {
        if (literal !== "") out.push({ kind: "literal", text: literal });
        literal = "";
        name = "";
      } else if (ch === "}") {
        return undefined;
      } else {
        literal += ch;
      }
    }
    if (name !== undefined) return undefined;
    if (literal !== "") out.push({ kind: "literal", text: literal });
    return out;
  }

  /** The names a template's placeholders use, in order and repeated as they appear; undefined when malformed. */
  static placeholders(template: string): string[] | undefined {
    return EngineTextRenderer.segments(template)?.flatMap((segment) => (segment.kind === "argument" ? [segment.name] : []));
  }

  /** At most the two largest units, abbreviated; under a second (and above zero), in milliseconds. */
  static duration(ms: number, language: Language): string {
    const parts: { unit: DurationUnit; value: number }[] = [];
    if (ms > 0 && ms < 1000) {
      parts.push({ unit: "milliseconds", value: ms });
    } else {
      let seconds = Math.floor(ms / 1000);
      for (const [unit, size] of DURATION_UNITS) {
        const count = Math.floor(seconds / size);
        seconds -= count * size;
        if (count > 0 && parts.length < 2) parts.push({ unit, value: count });
        else if (parts.length > 0) break;
      }
      if (parts.length === 0) parts.push({ unit: "seconds", value: 0 });
    }
    return formatDuration(parts, language);
  }

  template(code: string, language: Language): string | undefined {
    return language === "es" ? this.catalog.spanishTemplates.get(code) : this.catalog.englishTemplates.get(code);
  }

  private renderAt(text: Text, language: Language, depth: number): string {
    if (depth > EngineTextRenderer.maxDepth) return text.text;
    const filled = this.fill(text, language, depth);
    return filled === undefined || filled === "" ? text.text : filled;
  }

  /** The template of the code filled in one pass (inserted values are never read again as placeholders), or undefined. */
  private fill(text: Text, language: Language, depth: number): string | undefined {
    const declared = this.catalog.arguments.get(text.code);
    const template = this.template(text.code, language);
    if (declared === undefined || template === undefined) return undefined;
    const segments = EngineTextRenderer.segments(template);
    if (segments === undefined) return undefined;
    const values = new Map<string, string>();
    for (const argument of declared) {
      const value = this.format(argument, text, language, depth);
      if (value === undefined) return undefined;
      values.set(argument.name, value);
    }
    let out = "";
    for (const segment of segments) {
      if (segment.kind === "literal") {
        out += segment.text;
        continue;
      }
      const value = values.get(segment.name);
      if (value === undefined) return undefined;
      out += value;
    }
    return out;
  }

  private format(argument: CatalogTextArgument, text: Text, language: Language, depth: number): string | undefined {
    const name = argument.name;
    switch (argument.kind) {
      case "string":
        return argString(text, name);
      case "int": {
        const value = argInt(text, name);
        return value === undefined ? undefined : String(value);
      }
      case "duration_ms": {
        const ms = argInt(text, name);
        return ms === undefined || ms < 0 ? undefined : EngineTextRenderer.duration(ms, language);
      }
      case "time_ms": {
        const ms = argInt(text, name);
        if (ms === undefined || ms < 0 || ms > EngineTextRenderer.maxTimeMs) return undefined;
        return new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(ms));
      }
      case "text": {
        const nested = argText(text, name);
        return nested === undefined ? undefined : this.renderAt(nested, language, depth + 1);
      }
      case "text_list": {
        const items = argTextList(text, name);
        if (items === undefined || items.length > EngineTextRenderer.maxListItems) return undefined;
        return new Intl.ListFormat(language, { type: "conjunction" }).format(items.map((item) => this.renderAt(item, language, depth + 1)));
      }
      default:
        return undefined;
    }
  }
}

type DurationUnit = "days" | "hours" | "minutes" | "seconds" | "milliseconds";

const DURATION_UNITS: readonly (readonly [DurationUnit, number])[] = [
  ["days", 86_400],
  ["hours", 3_600],
  ["minutes", 60],
  ["seconds", 1],
];

/** The abbreviations of each unit, as the Mac's `.abbreviated` units read. */
const UNIT_NAMES: Readonly<Record<Language, Readonly<Record<DurationUnit, string>>>> = {
  en: { days: "d", hours: "hr", minutes: "min", seconds: "sec", milliseconds: "ms" },
  es: { days: "d", hours: "h", minutes: "min", seconds: "s", milliseconds: "ms" },
};

function formatDuration(parts: readonly { unit: DurationUnit; value: number }[], language: Language): string {
  const numbers = new Intl.NumberFormat(language, { useGrouping: false });
  const words = parts.map(({ unit, value }) => `${numbers.format(value)} ${UNIT_NAMES[language][unit]}`);
  return new Intl.ListFormat(language, { type: "unit", style: "narrow" }).format(words);
}

const DEFAULT_RENDERER = new EngineTextRenderer();

/** `text` in `language` with the generated catalog: the one way from an engine `Text` to a visible string. */
export function engineText(text: Text, language: Language): string {
  return DEFAULT_RENDERER.render(text, language);
}

/** The renderer in the app's language, for components: `const text = useEngineText(); text(session.pendingPermission.message)`. */
export function useEngineText(): (text: Text) => string {
  const { language } = useTexts();
  return useCallback((text: Text) => engineText(text, language), [language]);
}

/** A `Text` from plain values, for tests and fixtures: `{ code, args, text }`. */
export function textOf(code: string, args: Record<string, unknown> | undefined, fallback: string): Text {
  return {
    code,
    text: fallback,
    ...(args === undefined ? {} : { args: new Map(Object.entries(args).map(([key, value]) => [key, KoeValue.of(value)])) }),
  };
}
