# Trademarks

The code in this folder is free software under the GNU General Public License version 3 or later (see [LICENSE](LICENSE)). The license covers the code, not the names and logos below. They are not licensed under the GPL.

## KoeCode's marks

- The name **KoeCode**.
- The KoeCode app icon, in every size and variant (`app/src/main/res/drawable/ic_launcher_*.xml` and `app/src/main/res/mipmap-anydpi/`).
- **Koe**, the fox mascot, and its artwork (`core/ui/src/main/kotlin/ai/koecode/ui/KoePixelArt.kt`, drawn from the Mac's `KoePixelArt`).

They belong to Think Big Labs S.L.

You may use the name KoeCode to refer to this project, for example to say that your work is based on it or works with it. You may build and run the app unchanged, for your own use, with its name and icon.

If you distribute a modified version, give it another name, another icon and another application id, and do not suggest that Think Big Labs S.L. made or endorses it. Replace the files above, `app_name` in `app/src/main/res/values/strings.xml`, the `applicationId` in `app/build.gradle.kts` and the `KoeCode` strings in the texts.

## Third-party marks

- **Agent logos** (`app/src/main/res/drawable/agent_icon_*.xml` and `app/src/main/res/drawable-night/agent_icon_*.xml`, generated from the common source `../assets/agents/icons/`): the logos of the agents a session can run are trademarks of their holders. `../assets/agents/icons/attributions.json` records, for each agent of the engine's catalogue, the holder, where the logo comes from and where its brand guidelines are, and whether it draws its own logo or the generic icon. Each logo is shown unmodified, only to identify the agent. An agent whose logo cannot be drawn in the common icon format without changing it draws the generic icon next to its name. The agents' names (Claude, Codex, Gemini and the others the app lists) are trademarks of their owners.
- The generic agent icon (`generic`) is KoeCode's own artwork, under the GPL.

KoeCode shows an agent's logo only to identify which agent a session runs. Using it does not mean that its owner endorses KoeCode. The agents' logos are not covered by the GPL, and a distribution of a modified version must follow their owners' brand guidelines or replace them: change their entries in `../assets/agents/icons/attributions.json` to `generic`, delete their SVGs and run the generator, as its [README](../assets/agents/README.md) says. Every agent then draws the generic icon.
