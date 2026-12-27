/*
 * «Create your first project», the empty home's main way in: the new project form, where the user picks the folder of
 * their code and names it; «Create» opens its main session. The form is the one the sidebar's «+» opens, which the
 * sidebar's header paints: while the sidebar is collapsed, this card paints it.
 */
import { HomeCard, type SlotContribution, slot, useApp, useNavigation } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { NewProjectDialog } from "./NewProjectDialog";
import { newProjectForm } from "./newSession";

export const homeProjectSlot: SlotContribution = slot("window.homeCards", { id: "project", order: 10, render: () => <HomeProjectCard /> });

function HomeProjectCard(): ReactNode {
  const app = useApp();
  const t = useText();
  const { sidebarCollapsed } = useNavigation();
  return (
    <HomeCard
      id="project"
      art="project"
      main
      title={t("home_project_title")}
      text={t("home_project_text")}
      action={{ label: t("new_project_ellipsis"), icon: "folder.badge.plus", primary: true, onClick: () => newProjectForm(app.client).show() }}
    >
      {sidebarCollapsed && <NewProjectDialog />}
    </HomeCard>
  );
}
