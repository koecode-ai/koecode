// The engine-text renderer lives in @koe/shell, so every package with a lock or a refusal reaches it; the sessions'
// files keep importing it from here.
export { type EngineTextCatalog, EngineTextRenderer, GENERATED_ENGINE_TEXTS, type TemplateSegment, engineText, textOf, useEngineText } from "@koe/shell";
