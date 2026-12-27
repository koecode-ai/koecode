In **Settings › Notifications** you choose what KoeCode alerts you about and how it sounds.

## On the device you’re using

::: mac ios android
**Notifications** tells you whether the system lets KoeCode alert you. If permission is missing, choose **Allow**. If you denied it, **System settings…** takes you to where you change it.
:::

::: desktop
Windows allows notifications by default. If you turned them off, choose **System settings…** to enable them again. Linux has no permission prompt.
:::

::: ios android
**When you receive alerts** tells you whether alerts also arrive when the app is closed (**Always**) or only **While the app is open**. Getting them with the app closed needs [KoeCode Pro](koe-guide:account).
:::

::: mac ios desktop
- **Sound when waiting for your reply:** plays when something needs you, including when Koe asks you a question. It starts as **Chime**.
- **Sound for other alerts:** for plans, messages from Koe and replies. It starts as **Soft**.

You hear a sound when you choose it. **None** leaves the alert silent.
:::

::: ios
Alerts that arrive with the app closed use the same sounds.
:::

::: android
**Sound when waiting for your reply** plays when something needs you, and **Sound for other alerts** for plans, messages from Koe and replies. Tap them to change them in Android’s settings. They start as **Chime** and **Soft**. If you had already chosen another one in Android, it stays.

Without Google Play services, alerts only arrive while the app is open.
:::

**Check delivery** sends you a test notification when you press **Test**.

::: mac desktop
**Check on your devices** shows when devices are linked and the engine supports it. **Test** sends each one a test. **Sent** confirms sending, though the notification may take time to appear.
:::

## What you get notified about

- **When something needs your reply:** permissions, questions and stalled sessions or plans. On by default.
- **When a plan finishes:** so you can review and merge it. On by default.
- **When Koe writes to you:** what it tells you along the way. On by default.
- **When a session finishes replying:** one alert per reply, which can be a lot. Off by default.

Questions from Koe always reach you. The engine saves your choices and shares them across devices. You can change them even if this device isn’t allowed to alert you or another engine needs an update.

The short tone that plays in voice mode when another session finishes is in [Conversation](koe-guide:conversation).

## How alerts arrive

The engine decides every alert, the same for every agent, and sends it to all your devices at once: computers, phones, tablets and watches. It alerts you when a session asks for a permission, asks you a question, is blocked (it tells you why: it ran out of usage, the disk is full…) or finishes its turn, when a plan needs you or finishes, and when Koe escalates something to you or tells you something. Each alert reaches each device once, and when it is no longer needed (you answer it anywhere, the session goes on, the plan moves) it is withdrawn from all of them.

A session Koe looks after (with its 🐾) tells Koe first, and you only hear from it if Koe escalates it; permissions always come to you. See [Koe on its own](koe-guide:koe).

::: ios android
With the app closed, the alerts come from the engine as push notifications, through KoeCode's relay, which never sees what they say.
:::

::: mac desktop
While KoeCode runs, this computer shows the engine's alerts as its own notifications.
:::

## Answer from the notification

::: mac ios
Without opening the app:

- a permission: **Allow** or **Deny**;
- a question or an escalation of Koe's with four options or fewer: the option you want;
- something Koe asks you to do: **Done**.

On a phone, everything that answers except **Deny** asks you to unlock it. **Open**, or tapping the alert, takes you to what it names: the session, the plan or Koe's chat. If the answer doesn't reach the engine, an alert says so, with **Open** to answer in the app. If another device had already answered it, nothing happens.
:::

::: watch
Answer a permission from the notification itself with **Allow** or **Deny**, without opening the app (on a phone, **Allow** asks you to unlock it); **Open** takes you to the session.
:::

::: android
Answer from the notification itself, without opening the app: a permission with **Allow** or **Deny**; a simple question or an escalation from Koe with few options, with the option you want; something Koe asks you to do, with **Done**. On a phone, **Allow** and **Deny** work without unlocking it; everything else asks you to unlock it. If the answer doesn't reach the engine, the notification says so and keeps its buttons; if another device had already answered, nothing happens. Tapping the alert takes you to what it names, such as the session or the plan.
:::

::: desktop
On Linux, if your desktop puts buttons on notifications, you answer without opening the app: **Allow** or **Deny** a permission, one of the options of a question or of an escalation from Koe, or **Done**. If the answer can't go through (no connection, or it was already answered), another notification tells you. Clicking the notification opens what it's about; without buttons, that's all it does.
:::
