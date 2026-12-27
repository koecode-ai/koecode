# Trademarks

The code in this folder is free software under the GNU General Public License version 3 or later (see [LICENSE](../LICENSE)). The license covers the code, not the names and logos below. They are not licensed under the GPL.

## KoeCode's marks

- The name **KoeCode**.
- The KoeCode app icon, in every size and variant (`src-tauri/icons/`).
- **Koe**, the fox mascot, and its artwork (the fox drawn by `packages/shell/src/ui/KoeFox.tsx`).

They belong to Think Big Labs S.L.

You may use the name KoeCode to refer to this project, for example to say that your work is based on it or works with it. You may build and run the app unchanged, for your own use, with its name and icon.

If you distribute a modified version, give it another name and another icon, and do not suggest that Think Big Labs S.L. made or endorses it. Replace the files above, the product name in `src-tauri/tauri.conf.json` and the `KoeCode` strings in the texts.

## Third-party marks

- **Agent logos** (`packages/sessions/assets/agents/`, generated from the common source `../assets/agents/icons/`): the logos of the agents a session can run are trademarks of their holders. `../assets/agents/icons/attributions.json` records, for each agent of the engine's catalogue, the holder, where the logo comes from and where its brand guidelines are, and whether it draws its own logo or the generic icon. Each logo is shown unmodified, only to identify the agent. An agent whose logo cannot be drawn in the common icon format without changing it draws the generic icon next to its name. The agents' names (Claude, Codex, Gemini and the others the app lists) are trademarks of their owners.
- The generic agent icon (`generic`) is KoeCode's own artwork, under the GPL.
- **App Store and Google Play badges** (`../assets/mobile-apps/badges/`, on the welcome's «Link your phone» page): the official «Download on the App Store» and «Get it on Google Play» badges, in English and Spanish, exactly as Apple and Google publish them. They are not under the GPL: each is used under its holder's limited licence and guidelines (Apple's [App Store marketing guidelines](https://developer.apple.com/app-store/marketing/guidelines/), Google's [Google Play badge guidelines](https://partnermarketinghub.withgoogle.com/brands/google-play/google-play/lockups-icons-badges/)), unmodified, only to link to KoeCode's listing in each store. Apple and the Apple logo are trademarks of Apple Inc., registered in the U.S. and other countries. App Store is a service mark of Apple Inc. Google Play and the Google Play logo are trademarks of Google LLC. `../assets/mobile-apps/stores.json` records where each badge comes from and its digest. A distribution of a modified version must follow those guidelines or take the badges out of its welcome; that folder's [README](../assets/mobile-apps/README.md) says where each app shows them. The illustration of the devices on the same page (`../assets/mobile-apps/devices-*.svg`) is KoeCode's own artwork, under the GPL.
- The branded file icons the build copies from `apple/Shared/FileExplorer/Resources/FileIcons/` (logos of languages and tools) are trademarks of their respective owners. The icon set is under CC BY-SA 4.0; see Help › Licenses in the app.

KoeCode shows an agent's logo only to identify which agent a session runs. Using it does not mean that its owner endorses KoeCode. The agents' logos are not covered by the GPL, and a distribution of a modified version must follow their owners' brand guidelines or replace them: change their entries in `../assets/agents/icons/attributions.json` to `generic`, delete their SVGs and run the generator, as its [README](../assets/agents/README.md) says. Every agent then draws the generic icon.
