In **Settings › General** you choose how KoeCode looks and what happens to your sessions when you open it.

## Appearance

**Light** and **Dark** fix the look of the app. **System** uses the one your device has. Each device keeps its own.

::: ios android
**Keep screen on** lets you choose how long KoeCode prevents auto-lock on this device after the last touch or keypress. After that, or when you leave the app, the system takes over.
:::

::: mac desktop
## System

**Prevent sleep** keeps this computer awake so your agents can go on working. If it sleeps, the engine stops and your other devices can’t connect.

- **Never:** the computer sleeps as usual.
- **Idle only:** the computer stays awake even when nobody touches it.
:::

::: mac
- **Always:** it never sleeps, even with the lid closed. Requires external power.
:::

::: desktop
- **Always:** it never sleeps. On Linux, closing the lid doesn’t put it to sleep either, even on battery power.

You only see the options your system supports.
:::

::: mac desktop
**Start at login** opens KoeCode when you sign in to the computer, so your sessions are ready without opening the app yourself.
:::

## Sessions

- **Open sessions in:** choose **Terminal** or **Chat** as the first view. It only applies to this device: computers and tablets start with **Terminal**, and phones with **Chat**. You can switch at any time inside each session.
- **Restore sessions on launch:** reopens the sessions you had open when you closed KoeCode.
- **Start each session when you use it:** shown when sessions are restored. You see them in the list and can read their history right away, and the agent starts when you open the session or send it a message, including by voice, from Koe or from another session. If you turn it off, every agent starts at launch.

Koe and sessions with queued messages or plans that need them start on their own. An interrupted turn stays as it was.

::: ios android
The two restore options belong to each engine. With several engines, choose which one in **Show settings for**.
:::
