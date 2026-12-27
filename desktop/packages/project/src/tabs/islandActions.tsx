/*
 * The project feature's buttons in the title's island (the slot `session.islandActions`, the table `panelIsland`):
 * «Cerrar terminal» while the shell's panel has the focus and «Cerrar la página» while the page's has it.
 */
import { type SlotContribution, slot } from "@koe/shell";
import { CloseWebPageAction } from "../web/WebTab";
import { CloseTerminalAction } from "./ShellTab";

/** The contribution to `session.islandActions`: the shell's and the page's close, each where the table names it. */
export const islandActionsSlot: SlotContribution = slot("session.islandActions", {
  id: "project-island-actions",
  order: 1,
  render: ({ ref, actions, closeView }) => (
    <>
      {actions.includes("closeTerminal") && <CloseTerminalAction sessionRef={ref} closeView={() => closeView("shell")} />}
      {actions.includes("closeWebPage") && <CloseWebPageAction sessionRef={ref} />}
    </>
  ),
});
