export { LANGUAGES, languageOf, type Language } from "./language";
export {
  createTexts,
  formatText,
  pluralForm,
  TEXT_TABLES,
  TextsError,
  type CreateTextsOptions,
  type TableText,
  type TextArg,
  type Texts,
  type TextTable,
  type Translate,
} from "./texts";
export {
  PLURAL_ARGUMENTS,
  type SpokenArguments,
  type SpokenKey,
  type TextArgument,
  type TextArguments,
  type TextKey,
} from "./generated/keys";
export { TextsProvider, useText, useTexts } from "./react";
export * from "./connection";
