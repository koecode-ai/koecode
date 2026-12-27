Find what's happening and try the fix next to it.

## It doesn't hear me

| If you see… | Do this |
|---|---|
| The microphone red and crossed out | You muted it: tap it. |
| The microphone red with a question mark | Only silence is coming in. It's usually muted outside the app: the car, the headphones, a closed laptop lid, or the system's input device and volume. |
| A notice that the microphone is busy | End the call or close the app that's using it. |
| **Finish** in orange | The agent is working or speaking and the mic is paused. Wait for the tone, or skip the reading with the skip ![](sf:forward.fill) button. |

::: mac ios
The busy notice reads "Another app is using the microphone".

Your voice is turned into text on the device itself. The first time you use a language, the system downloads its recognition: if the bar says it is missing, connect to the internet and turn voice on again. If it says the device can't recognize that language, choose another one in **Settings › Conversation**.
:::

::: desktop
The busy notice reads "The microphone is busy". If you see "No microphone found", connect one and try again. If the bar asks for the speech recognizer or a voice, **Download** them (also in **Settings › Conversation**).
:::

> **Note:** the first time, check that KoeCode may use the microphone.

::: mac ios
The permission is in the system settings. If you denied it, the app offers to open them.
:::

::: android
The permission is in Android's settings for the app.
:::

::: desktop
Linux and Windows don't ask per app: KoeCode uses the system's input device.
:::

## It cuts me off, or takes too long to send

Adjust **Settings › Conversation › Send after a pause of**: higher if you pause a lot while thinking, lower if you want quick answers.

## It doesn't understand my language

In **Settings › Conversation**, check that **Language** is the one you speak. Under **Check that KoeCode understands you**, choose **Test…**: KoeCode repeats what it heard and, if your language is missing, tells you what to download.

## It doesn't read the answers

- Check whether the bar's speaker is muted (in voice mode).
- Check the device's volume and the voice chosen in **Settings › Conversation**.
- Only the open session is read: when another one finishes, a short tone plays.

## Voice turns itself off

- You turned voice on from another device that has **Switch voice between devices** on.
- The Bluetooth headphones disconnected and **Turn off when headphones disconnect** is on.

Both settings are in [Conversation](koe-guide:conversation).

::: ios android
Locking the phone or switching apps doesn't turn it off: voice goes on with the screen locked or the app in the background.
:::

## An agent can't be chosen or doesn't start

When the engine can't run an agent, the agent is not offered for new sessions and its sessions don't start; the message says why and what to do.

- **"… command was not found":** the agent is not installed on the engine's computer, or its folder is neither on your terminal's PATH nor the one its official installer uses. Install it, or add its folder to PATH, and try again.
- **"… is too old" or "The version of … could not be read":** KoeCode needs a newer version of that agent (Claude Code 2.1.335 or later). Update it with the command the message gives, such as `claude update`, on the engine's computer.

## The agent is stuck

Look at the **What's waiting for you** view: it says what each session is waiting for.

- **Asks for permission:** answer with the buttons of its card in the chat (the agent's options, such as **Allow**, **Always** or **Reject**), in the terminal or, with voice on, by saying "allow", "always" or "cancel".
- **Has a question:** pick an option in the chat or answer in the terminal.
- **Message from another session awaiting approval:** approve it in that session's terminal (page [Messages between sessions](koe-guide:messaging)).
- **A plan says Needs attention:** a step is stopped waiting for its owner. Answer it in the **Plan** tab, or by talking to a session of the project or to Koe.

## The engine doesn't connect

When no engine is connected, the app says so and what to check. **Retry** tries again.

- The device has a network: Wi-Fi or mobile data.
- The engine is running on its computer (KoeCode open, or `koecode serve`), and the computer is awake.
- **An engine on its own on Windows** runs while you're signed in to that computer: it starts when you sign in.
- On the engine’s computer, open **Settings › Engines**, choose this computer’s engine and look at **Accepted connections**.
- If you use **From any network**, check that the computer has Internet access and the tunnel is running. If the relay is set to **None**, the tunnel is off even when the switch is on.
- If you use **From your network**, check that it’s on and the firewall allows the connection. If you use a VPN, check that it’s active on both devices.
- **"No longer recognizes this computer" or "This engine needs to be paired again":** pair it again (page [Phones and other devices](koe-guide:devices)).
- **"This engine needs an update":** the engine has an older version, which the apps no longer connect to. Update KoeCode on the engine's computer.
- **With several engines:** the one that doesn't connect is marked; tap it to see why and what to do, and tap **Retry**. The sessions of the others keep working.

::: android
Pulling the session list down tries again too.
:::

::: mac desktop
## This computer's engine doesn't start

"No connection to the engine" or "The engine could not start": open **Settings › Engines**, go to the computer’s engine (**This computer** on a Mac, **Engine of this computer** on Windows and Linux) and choose **Restart engine…** to try again.

## Another engine has lost its connection

Content that’s already loaded stays available in read-only mode. You can queue messages. Sessions on other engines keep working.

- A grey arc around the avatar means the app is trying to connect. If the connection fails, a red ring appears and stays in place during retries.
- Click the avatar to open the notice. Follow its advice or click **Engine details** to open that engine’s page in **Settings › Engines**.
:::

## The preview doesn't load

When a page from the engine's computer can't be shown on this device, the preview says why instead of the page:

- **Update the engine:** the engine's version can't show its localhost pages on other devices. Update KoeCode on the engine's computer.
- **Port not served:** no server of yours is listening on that port of the engine's computer, or it's a port the engine never serves (below 1024, its own or another user's). Start the server, or ask the agent to, leave it on localhost, and reload the page.
- **Too many connections:** the page opened more connections at once than the engine allows. Reload it in a moment.
- **Engine not connected:** this device isn't connected to the engine now. When it is again (see "The engine doesn't connect", above), reload the page.
- **The agent says the app can't preview the engine's localhost:** this device's KoeCode is too old for it. Update the app.

::: ios
- **Port in use:** another app on this device uses the same port. Close that app, or ask the agent to start the server on another port.
:::

::: mac
- **HTTPS pages can't be shown:** another engine's server that only serves https can't be shown here. Ask the agent to serve it over http, on localhost.
:::

::: android
- **Not available on this device:** this device's Android System WebView is too old. Update it and open the page again.
:::

## Notifications don't arrive

- In **Settings › Notifications**, check whether the top says permission is missing: the button takes you to where you change it.
- Check that the alert you want is on and press **Test** to receive a test notification. Every option is in [Notifications](koe-guide:notifications). Changing the switches needs a connected engine.
- A session Koe looks after (with its 🐾) tells Koe first: you hear from it only if Koe escalates it.

## Something this guide describes is missing

- Update KoeCode on the engine's computer and on the device you're using. How to do it and which version you have: [Help and About](koe-guide:help).
- If a page says "This page isn't available right now.", your version doesn't include it: update the app.

## I changed the project context and the agent doesn't know

Context is applied when a session starts: close the session and open it again.
