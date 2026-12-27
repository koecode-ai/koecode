Tap the waveform ![](sf:waveform) button **once** and the conversation keeps going, turn by turn: you speak, you pause, the agent works and answers out loud. It's a conversation, not push-to-talk. To stop, tap **"Finish"**.

## Turning voice on and off

1. Tap the round waveform ![](sf:waveform) button once, at the bottom right of the session.
2. After a short spinner a tone plays: it's listening.
3. While voice is on, the button turns into **"Finish"**, with a microphone level meter. Tap it to turn voice off.

::: ios
> **Note:** don't hold it or tap it after each sentence. Holding it for 2.5 s starts [recording mode](koe-guide:recording); if that happens by accident, tap "Finish".
:::

::: desktop
> **Note:** the first time, the bar offers to **Download** the speech recognizer (Parakeet) and the voice. They work offline, on this computer.
:::

## How a turn goes

1. **You speak** naturally when the tone plays. What you say shows in the chat as your next message; on other tabs it floats above the bar. If you'd rather not see it, turn off **Show what I say as I speak** in [Conversation](koe-guide:conversation): it's still sent the same.
2. **You pause** and it sends itself: KoeCode transcribes your sentence and sends it to the agent. A "sent" tone plays.
3. **The agent works**: you'll hear soft sounds while it uses tools.
4. **It answers out loud**; when it finishes the tone plays and it listens again.

> **Tip:** if it cuts you off mid-thought, raise **Settings › Conversation › Send after a pause of**; if it's slow to send, lower it. In a long dictation, after 10 s of speech, it waits at least 3 s before sending, so you can stop to think.

## What the colour of "Finish" means

| Colour | What's happening |
|---|---|
| ![blue](sf:circle.fill) Blue | It's listening: your turn. |
| ![green](sf:circle.fill) Green | It hears your voice. |
| ![orange](sf:circle.fill) Orange | Getting ready, transcribing, waiting for the agent or speaking. It isn't listening. |
| ![gray](sf:circle.fill) Grey | You muted the microphone. |

While the agent works or speaks, the microphone is paused: **you can't interrupt it by talking**. Use the bar's buttons.

## The bar's buttons in voice mode

::: mac desktop
The voice controls stay on the left and **Finish** on the right. In chat, type or paste into the field between them and press **Enter**. Your microphone setting stays the same and you hear the reply if the speaker is on.

If you’re dictating, your speech and typed text go as separate messages. Sending text during playback skips the current reading. On other tabs your draft stays hidden until you return to chat or end voice mode.
:::

::: ios android watch
In voice mode the bar is the same on every tab and has no text field: the buttons on the left and **"Finish"** on the right. What you had typed waits, hidden, and comes back when you finish.
:::

| Button | What it does |
|---|---|
| ![](sf:mic.fill) Microphone | Mutes the mic without leaving voice mode (say, to talk to someone next to you). |
| ![](sf:speaker.wave.2.fill) Speaker | Stops reading answers out loud; after each one the tone plays and it listens again. |
| ![](sf:stop.fill) Stop | Shows up while the agent works and stops what it's doing, as in the chat. |
| ![](sf:forward.fill) Skip | Shows up while it speaks and cuts the answer short. |

If you mute while a finished phrase is being transcribed, it stays in the text field without being sent. If you were answering a permission, the request stays open.

::: mac
**Esc** does the matching thing for the moment:

| If… | Esc… |
|---|---|
| it's speaking | skips the reading |
| it's hearing you | discards what you're saying |
| a permission is pending | denies it |
| it's working | cancels the work |
:::

::: android
The ongoing notification has the same controls, so you can drive voice without opening the app.
:::

::: ios android
With the mic muted, what voice shows on the lock screen says **Microphone muted** and then what the session is doing: for example, «Microphone muted · Processing...».
:::

::: ios
Muted, the iPhone stops recording and the orange dot goes off, but voice mode keeps going in the background and reads you the answers.
:::

> **Note:** if the microphone turns red with a question mark, it's only getting silence: it's usually muted outside the app (the car, some headphones, a closed laptop lid).

## Answering a permission

When the agent needs permission (editing a file, running a command…), it tells you "I need permission to…" and lists the options. Answer out loud:

| Say | And it… |
|---|---|
| "Allow" (or "yes", "okay", "sure") | Allows it this time. |
| "Always" | Allows it and won't ask again for the same thing. |
| "Cancel" (or "no") | Denies it. |

If it doesn't understand, it repeats the options. A question with options is answered by saying the option.

If it asks while you’re dictating, what you were saying isn’t taken as the answer: it stays in the text field, and then you hear the permission.

## Common situations

- **I work with several sessions:** voice talks to the open session. Going back to one with an unheard answer, it reads it to you; if another finishes while voice is on, a short tone plays.
- **An answer arrives while it's your turn** (a message from another session, a background task's notice): it doesn't talk over you; it reads it once you've been quiet for 2 s.
- **I lock the phone or switch apps:** voice goes on, with the screen locked or the app in the background.
- **I move to another device:** turning voice on in one turns it off in the other.
- **What it hears is not meant for the agent** (you are talking to someone else, the TV is on): after two messages in a row like that, the agent turns voice mode off on its own. A closing tone plays and the chat says the agent closed it and why; turn it on again whenever you want.
- **I want to turn voice off without touching anything:** say «close voice mode», to Koe or to any session, and the agent turns it off on the device you are speaking from.
- **I take my Bluetooth headphones off:** voice mode stops, so it doesn't carry on through the speaker (unless another device, like the car, takes the conversation).
- **I'd rather type:** use the **Message the agent** field below the chat, or the agent's terminal (see [Inside a session](koe-guide:session)).

## Voice settings

The language, the voices, the sounds, the pause before sending and the downloads are chosen in [Conversation](koe-guide:conversation).
