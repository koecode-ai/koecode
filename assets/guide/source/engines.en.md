An **engine** is the program that runs your sessions: it starts the agents and keeps the conversations, projects, tasks and plans. The app only connects to it and shows it. That's why a session keeps working when you close the app, and your phone sees the same as your computer.

The engine comes with the KoeCode app on a Mac, Windows or Linux computer, or runs on its own as a service on a computer or a server.

## This computer's engine and other ones

::: mac desktop
| Engine | What it is |
|---|---|
| **This computer** | The one that comes with the app. It's always first in the list, and the app starts it when it isn't running. |
| **Other computers** | An engine on another computer or a server, added with **Add engine**. |

Each engine's sessions show in the sidebar, in their own group.
:::

::: ios android
A phone or tablet has no engine of its own: it connects to the engines you pair with it, and their sessions share one list.
:::

How to add an engine, and how several work together: [Phones and other devices](koe-guide:devices).

## Opening an engine’s page

::: mac desktop
In **Settings › Engines**, click an engine to see its state, its version and its actions: change its name or its colour, restart it, or remove another computer's engine (removing it deletes nothing on it). This computer's engine updates with the app.

On the page of this computer's engine, **Paired devices** shows the phones, tablets and computers that can connect. **Pair device** adds one, **Unpair…** removes one and **Unpair all…** removes them all.
:::

::: mac
- **Login agent:** **Open Login Items** takes you to the system settings, where you allow the engine to keep running after you quit the app.
- **Engine log:** **Show the log** reveals the file where the engine writes down what it does. It helps when looking into a failure.
:::

::: ios
In **Settings › Engines**, tap the info button ![](sf:info.circle) next to the engine.
:::

::: android
In **Settings › Engines**, tap an engine. You can edit its name and color, check its version and fingerprint, update it when available or restart it. **Accepted connections** shows the addresses and relay of each active route. You get a warning before cutting your current connection. **Connection** shows whether the route is direct or relayed. When offline, you can see when you last connected, change the address for this app alone and retry.
:::

The **Agents** and **Koe** settings belong to each engine: with several engines, pick the engine at the top of those pages.

## Checking how you’re connected

::: desktop
Under **Engine**, edit the name and press Enter to save or Escape to cancel. All devices share the name and color. For a remote engine, **Connection** shows how you connected. You can check its fingerprint, update it when supported and restart it.

When a remote engine has an update, click **Update** next to **Version**. On Linux, **Keep the engine running after logging out** lets your sessions continue when you log out.

Click **Add…** or **Change…** to edit the alternative address. Clear it and save to remove it.

Under **Accepted connections**, turn a switch on to see its options. **From your network** shows addresses with ports and the **Alternative address** shared with other devices. **From any network** lets you change the relay. The app warns before closing the route in use.

When offline, you can change the address used by this app alone and retry. **Unlink this engine…** keeps sessions on the engine. Link it again to resume access.
:::

::: mac ios
On a linked engine’s page, **Connection** shows whether the route is direct or relayed. When offline, **Last connected** shows when it was last connected.

:::

::: mac
- **This computer** means you’re using the computer’s own engine.
:::

::: mac ios
Under **Engine**, edit the name and colour, check the fingerprint or restart the engine. If a remote engine has an update, tap **Update now**. Under **Accepted connections**, turn on **From your network** to see addresses and change the **Alternative address** for all devices. When offline, edit the address for this app alone by tapping **Change…** next to **Address**.
:::

## Getting connected again

A grey arc around the avatar means the app is connecting or reconnecting. If it fails, a solid red ring stays in place even during retries. Press the avatar to see why or open **Engine details**. Press outside to dismiss the notice.

You can keep reading the conversation, terminal and panels already loaded and queue a message. The session colour returns when you reconnect.

- **Cannot connect to the engine**. Check that its computer is on and online. This is the only failure the app retries automatically. Press **Retry** to try now.
- **This engine needs to be paired again**. If the engine revoked access or the app doesn’t recognise its certificate, verify the engine’s identity and use **Link again…** with a fresh code.
- **This engine needs an update**. Update KoeCode on the engine’s computer and press **Retry**.
::: mac desktop
- **The engine could not start**. Press **Retry** to start it again on this computer.
:::

If the notice says **Update KoeCode**, update the app on this device.

::: ios
**Update** opens the App Store.
:::

::: android
**Update** opens Google Play.
:::

::: mac
**Update** opens the KoeCode disk image download (.dmg).
:::

::: desktop
**Update** opens the downloads section of the KoeCode website.
:::

If a paused plan or blocked session reports **No connection** while the engine is still connected, the agent is having trouble reaching its service.

## Moving around Settings

::: mac
At the top, in the island next to the title, Settings shows where you are with breadcrumbs: the gear and, for example, **Settings › Engines › Mac mini**. The last one, in bold, is the page you see; click one of the earlier ones to go up to that level.

- Left of the breadcrumbs, the back button ![](sf:chevron.left) takes you back to where you were, one step at a time, and its tooltip says where (**Back to** and the place). If you opened an engine from a session's **Engine details**, back takes you to that session, and from Settings' first page you leave to where you were.
- **Esc** or **⌘[** do the same as back, except while you type in a field or with a dialog open.
- Hold down the back button, or right-click it, to see every place you came through, the nearest first, and pick one to go straight there.
- Switching sections in the sidebar, titled **Settings**, doesn't pile up: back returns to where you were before opening Settings.
:::

::: ios
On the iPad, Settings shows where you are at the top, in the island next to the title, with breadcrumbs: the gear and, for example, **Settings › Engines › Mac mini**. The last one, in bold, is the page you see; tap one of the earlier ones to go up to that level.

- Left of the breadcrumbs, the back button ![](sf:chevron.left) takes you back to where you were, one step at a time (**Back to** and the place). From Settings' first page you leave to the session you were in.
- With a hardware keyboard, **Esc** does the same as back, except while you type in a field or with a dialog open.
- Touch and hold the back button to see every place you came through, the nearest first, and pick one to go straight there.
- The gear at the foot of the sidebar only opens Settings. An engine opens as one more page, and you come back with back.
:::

::: desktop
At the top, in the island in the centre, Settings shows where you are with breadcrumbs: the gear and, for example, **Settings › Engines › studio**. The last one is the page you see; click one of the earlier ones to go up to that level.

- Left of the breadcrumbs, the back button ![](sf:chevron.left) takes you back to where you were, one step at a time, and its tooltip says where (**Back to** and the place). If you opened an engine from a session's **Engine details**, back takes you to that session, and from Settings' first page you leave to where you were.
- **Esc** or **Alt+←** do the same as back, except while you type in a field or with a dialog open.
- Hold down the back button, or right-click it, to see every place you came through, the nearest first, and pick one to go straight there.
- Switching sections in the sidebar doesn't pile up: back returns to where you were before opening Settings.
:::

::: android
On a tablet, the **Settings** sections appear on the left. On a phone, tap **Engines** in the list of sections.

- On a phone, back takes you from the engine page to **Engines**, then to **Settings**.
- On a tablet, switching sections in the list doesn't pile up: back returns to where you were before opening Settings.
:::
