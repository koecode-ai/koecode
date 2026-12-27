/*
 * The model pickers (an agent's default model, a plan's models): the family aliases first, as Claude Code lists them,
 * and the pinned versions behind «Otras versiones…». The list is what the engine
 * reads from the installed agent; nothing is fixed here.
 */
import { type TextKey, type Translate, useText } from "@koe/texts";
import { useState } from "react";
import { Select, type SelectProps } from "./Select";

/** A model as the engine lists it (`PlanModelOption`). */
export interface ModelOption {
  readonly value: string;
  readonly displayName: string;
}

/**
 * Whether `option` is a family alias (`opus`, `sonnet`). A pinned version is a full `claude-…` name.
 */
export function isModelAlias(option: ModelOption): boolean {
  return !option.value.startsWith("claude-");
}

/** The name of model `value`, or `value` where the engine lists no such model. */
export function modelName(models: readonly ModelOption[] | undefined, value: string): string {
  return models?.find((option) => option.value === value)?.displayName ?? value;
}

/** The value of «Otras versiones…», which shows the pinned versions without choosing anything. */
const OTHER_VERSIONS = "\u0000other";

/** The options of the picker: `first`, the aliases, then the pinned versions or the entry that shows them. */
export function modelSelectOptions(
  models: readonly ModelOption[],
  first: { value: string; label: string },
  current: string,
  expanded: boolean,
  t: Translate,
): { value: string; label: string }[] {
  const aliases = models.filter(isModelAlias);
  const pinned = models.filter((model) => !isModelAlias(model));
  const unknown = current !== first.value && !models.some((model) => model.value === current);
  const open = expanded || pinned.some((model) => model.value === current);
  return [
    first,
    ...aliases.map((model) => ({ value: model.value, label: model.displayName })),
    ...(unknown ? [{ value: current, label: modelName(models, current) }] : []),
    ...(pinned.length === 0 ? [] : open ? pinned.map((model) => ({ value: model.value, label: model.displayName })) : [{ value: OTHER_VERSIONS, label: t("model_other_versions") }]),
  ];
}

export interface ModelSelectProps extends Omit<SelectProps<string>, "options" | "value" | "onChange"> {
  models: readonly ModelOption[];
  /** The first option: the agent's own, or what is inherited. */
  first: { value: string; label: string };
  value: string;
  onChange: (value: string) => void;
}

/** A {@link Select} of models: aliases first, pinned versions behind «Otras versiones…». */
export function ModelSelect({ models, first, value, onChange, ...rest }: ModelSelectProps) {
  const t = useText();
  const [expanded, setExpanded] = useState(false);
  const options = modelSelectOptions(models, first, value, expanded, t);
  return (
    <Select
      {...rest}
      options={options}
      value={value}
      onChange={(picked) => {
        if (picked === OTHER_VERSIONS) setExpanded(true);
        else onChange(picked);
      }}
    />
  );
}

/** The text keys of the effort levels, the same on every agent. */
const EFFORT_TEXTS: Readonly<Partial<Record<string, TextKey>>> = {
  low: "effort_low",
  medium: "effort_medium",
  high: "effort_high",
  xhigh: "effort_xhigh",
  max: "effort_max",
};

/** An effort level's name in the app's language: Baja, Media, Alta, Muy alta, Máxima; the engine's otherwise. */
export function effortName(value: string, displayName: string | undefined, t: Translate): string {
  const key = EFFORT_TEXTS[value];
  return key === undefined ? (displayName ?? value) : t(key);
}
