Agents work on the computer running the engine. Leave it on with KoeCode open or the engine running as a service to continue your sessions on another device.

## Pairing a phone or tablet

1. On the computer, open **Settings › Engines**, go to its engine (**This computer** on a Mac, **Engine of this computer** on Windows and Linux) and choose **Pair device**. For a standalone engine, run `koecode pair`. Press `c` to ask the terminal to copy the link. If you can’t paste it, select the link and copy it manually.
2. On the phone or tablet, open **Settings › Engines › Add engine**.
3. Tap **Scan QR code** and point the camera at the engine’s code or use **Paste link**. Even if the **From any network** tunnel is the only way in, you can pair over mobile data. Neither option needs a PIN.

While the relay starts, you can use the PIN on your network. The QR code appears when startup finishes. If the relay fails to start, the code works on your network. A device that stays connected receives the remote address when the relay becomes available.

::: android
On first launch, tap **Scan code** or **Paste the link** on the welcome screen. If you choose a computer on your network or enter its address, check the fingerprint and type the PIN. The last digit submits it. You can then try voice or tap **Skip**. Tap **Next** on the notifications screen. If Android asks for permission, you can allow or deny it and continue.
:::

::: mac
**Copy the link** copies the pairing link.
:::

> **Note:** If neither route is available, enable one on the engine’s computer before opening the window. If the code expires, request a new one.

::: mac
On the computer, open **Settings › Engines › This computer › Paired devices** to pair or unpair a device.
:::

::: desktop
On the computer, open **Settings › Engines › Engine of this computer › Paired devices** to pair or unpair a device.
:::

::: ios
On first launch, tap **Next** on **Connect from anywhere**. If you decline local network access, you can still pair over the internet when the engine has **From any network** enabled.

Tap **Scan code** or **Paste the link**. Confirm only if you opened the link yourself. If camera access is off, tap **Open Settings** or paste the link.

You can also select a computer under **On your network** or tap **Enter the address**. For ports other than 8765, append a colon and the port number. Pairing starts when you enter the sixth digit of the PIN shown on the computer.

If you already use an engine, **Add engine** lets you sign in with Pro or unlink your current engine. Check the engine name before confirming.
:::

To change the name or colour, open the engine in **Settings › Engines**. All linked devices will see the change.

## Choosing how devices can reach the engine

::: mac ios desktop
In **Settings › Engines**, choose the engine and find **Accepted connections**.
:::

::: android
In **Settings › Engines**, tap the engine and find **Accepted connections**. To link another, tap **Add engine…**. Scan the QR code, paste the link or choose an engine on your network. If it is missing, tap **Enter the address**. For the last two options, enter the six digits shown on the other computer.
:::

Changes affect all paired devices. The switch shows your preference. Check the status and reason to see whether it’s working. If you lose the connection while saving, check again when you reconnect.

- **From any network** opens an end-to-end encrypted tunnel. Devices communicate directly when possible. If they need a relay, it sees only metadata. By default, the engine waits until you open the pairing window or a device is paired.
- **From your network** opens a port on every network the computer is on, including VPNs. You can see the addresses the engine advertises and their types. Under **Alternative address**, add, change or clear an address for everyone, such as a domain. Turning it off stops the announcements and keeps the alternative address saved.

To check your current route or add an address just for your device, see [Engines](koe-guide:engines).

Pages the agent shows you travel over the same connection. The server can stay on localhost. See [Project processes](koe-guide:processes).

## Changing the relay without losing access

Under **Relay**, choose **KoeCode** or **Custom** with an HTTPS URL. If the engine rejects the URL, it keeps the previous setting. If the relay was locked at startup, you can’t change it here. Turning off the tunnel keeps your relay choice, and changing the relay leaves the switch as it was.

::: mac ios desktop
To stop using a relay, turn off **From any network**. When you change relays, connected devices receive the new address. Others must connect once from your network or link again.
:::

::: android
Before choosing **None**, turn on **From your network** and check the engine page to make sure your device connects that way on the network you’ll use.

**None** turns off the tunnel even if **From any network** is on. With **From your network** and **None** or **Custom**, the engine uses no KoeCode servers to connect.
:::

> **Note:** If you also turn off **From your network**, only the engine’s computer can use it. Confirm only if you have access to that computer. To restore access, open **Accepted connections** there and turn on **From your network** or **From any network**. Without the app, you can enable direct connection with `koecode local-network on`.

**Change the remote address** invalidates the old address. Devices that miss the new address will need to connect directly or pair again.

::: ios android
## Using several engines

With [KoeCode Pro](koe-guide:account) you can use several engines at once. Without Pro you see the first one you paired.

- **Which engine each session is on:** when the list holds things of more than one engine, each row carries its engine's name.
- Tap an engine above the list to filter its sessions and see its status. Tap **All** to see them together again.
- **If an engine goes down:** only its sessions lose their connection; the others keep working.
- **Everything goes to its session's engine:** voice, permissions (from a notification too), Git, files and what you create. When you create a session you pick the engine.
- To remove one, open its page and tap **Unpair**. The others stay paired.
:::

::: mac desktop
## Connecting this computer to other engines

In **Settings › Engines › Add engine**, click **Paste** and confirm the engine. On the other computer, **Copy** puts the same link as the QR code on the clipboard. Keep it private.

If both computers are on the same network and **From your network** is on, click **Link** next to the engine under **On your network**. If it is missing, click **Enter the address** and enter its name or IP. Include the port if it differs from 8765. Type or paste the six-digit PIN. The last digit submits it. The window lasts five minutes. If it expires, click **New code** on the engine’s computer.
:::

::: mac desktop
With [KoeCode Pro](koe-guide:account) you can use several engines at once. Without Pro you see this computer’s engine.

- **What an engine can do on this computer:** its agents can copy to the clipboard, show you pages in the **Web** tab of their session and open web pages in your browser. Nothing else.

## Using several engines' sessions on this computer

Each engine's projects and sessions show together in the sidebar, grouped by engine: this computer's engine first (marked with a computer icon), then the others. Each engine is a card with its state's dot; click it to fold or unfold its projects. It stays that way when you reopen the app. Folded, the card shows ![](sf:bell.badge.fill) when one of its sessions has the bell. With a single engine the sidebar is the usual one.

- **Like this computer's:** open another engine's session and use it the same way, with the chat, **Message the agent**, permissions and questions, the agent's terminal, the status bar, cancelling and voice. Everything goes to its engine.
- **The project's tabs:** files, Git, plan, processes, tasks and context show its engine's. You can't show its files in this computer's file manager or open them with the default app, because they are on the other machine.
- **A terminal of your own:** the **Shell** tab opens a shell on the engine's machine, in the session's folder.
:::

::: mac
- **Its MCP servers:** the **MCP** tab isn't there for another engine's sessions. Edit them on that engine's computer.
:::

::: mac desktop
- **Its web pages:** the pages its agent opens show in the session's **Web** tab, those of the engine's localhost too (a dev server on that machine), at home or away. A link to the engine's localhost, in the terminal or the chat, opens there as well; other links open in your browser.
- **Which engine each thing belongs to:** with more than one engine, **What's waiting for you** and the notifications carry the engine's name. Answering a permission or a decision does it on its engine.
- **Koe:** each engine has its own. They are all at the foot of the session list, this computer's first, each with its engine's name and with **Pause Koe** and **What Koe did** in its ![](sf:ellipsis) menu.
- **Creating a session or a project:** with more than one engine, connected or not, **New session** and **New project** ask for the **Engine**. Inside a project, the ![](sf:plus) button creates on its engine. On another engine, the folder is one on that machine. If you pick an engine that is offline, the form doesn't offer its projects or agents: it tells you why and what to do, and when the engine is back you can go on without closing it.
:::

::: ios
## What you can do from each one

| | iPhone | iPad |
|---|---|---|
| Talk by voice | Yes | Yes |
| Agent chat and terminal | Yes | Yes |
| Tasks | Yes (one column at a time) | Yes |
| Files and Git | The chat's ![](sf:ellipsis.circle) menu | Yes |
| Shell | No | Yes |
| Plan | Summary on the project screen | **Plan** tab |
| Processes | ![](sf:play.rectangle) button on the project screen | Project bar |
| Context and knowledge base | The project's ![](sf:info.circle) button | **Context** tab |
| See a web page the agent opens | Yes | **Web** tab |
| Create sessions | Yes | Yes |
| Create projects | Yes | Yes |
:::

::: ios android
## Moving between sessions on iPhone and Android

Swipe sideways inside a session to move through all open sessions, even those in other projects. The most recent session is on the far right. Swipe right to go back to the previous one.

When you send a message by text or voice, answer a question or respond to a permission request on this phone, that session moves to the far right. Reading or swiping past a session leaves the order unchanged. Sessions you haven’t interacted with on this phone stay on the left in the order shown in **Active**.
:::

## Moving voice between devices

With **Switch voice between devices** on (the default, in [Conversation](koe-guide:conversation)), turning voice on in one device turns it off in the others. So you can start on the computer and carry on on your phone when you leave home, without two voices talking. It works between the devices connected to the same engine: the computer that runs it and the phones and tablets paired with it. The switch counts on the device where you turn voice on.

::: watch
## Apple Watch

The watch app is a voice remote that works through the iPhone (it doesn't play audio; if it doesn't connect, open the iPhone app). From the watch you can:

- turn **Voice mode** on or off;
- mute the mic;
- **Cancel** the work and **Skip** the reading (on watches that support it, also with the double tap gesture);
- **Clear** the context (it asks you to confirm).

Swipe sideways to go to the previous or next open session. Scroll down to the second screen to see the session list by project and tap the one you want.
:::
