import { accountFeature } from "@koe/account";
import { distributionFeature } from "@koe/distribution";
import { enginesFeature } from "@koe/engines";
import { organizationFeature } from "@koe/organization";
import { type PageWebViewCapabilities, createProjectFeature } from "@koe/project";
import { sessionsFeature } from "@koe/sessions";
import { coreFeature, type Feature } from "@koe/shell";
import { voiceFeature } from "@koe/voice";

/**
 * The features of the app, one line each. A new feature adds its own line here and touches nothing else outside its
 * package. `composeApp(features)` builds every registry from this list. What the core's page
 * webview can do (`web_capabilities`) decides whether the project feature announces the screenshot.
 */
export const features = (page: Pick<PageWebViewCapabilities, "screenshot">): readonly Feature[] => [
  coreFeature,
  sessionsFeature,
  organizationFeature,
  enginesFeature,
  createProjectFeature(page),
  distributionFeature,
  voiceFeature,
  accountFeature,
];
