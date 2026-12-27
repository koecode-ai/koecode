Each session's **Files** and **Git** tabs let you review, touch up and commit what the agent does.

::: ios android
On a phone they are in the chat's ![](sf:ellipsis.circle) **More** menu and open full screen.
:::

## Opening and editing a file

1. In **Files**, tap a file in the tree. Colours show its Git status: modified, new, deleted, renamed or in conflict.
2. It opens in a tab with a full editor. An orange dot marks unsaved changes.

   In a `.md` or `.markdown` file, use the eye button to read the formatted text, including unsaved edits. Switch back to source to edit. Each tab remembers its view until you close it.

3. Save it.

::: mac
Save with **⌘S**.
:::

::: ios
On iPad, save with the ![accent](sf:checkmark.circle.fill) button in the tab strip.
:::

::: desktop
Save with **Ctrl+S**.
:::

- Images open in a viewer with zoom.
- The context menu copies the full path or the name.
- The open file updates by itself when it changes on disk, whoever changes it. What you have typed and not saved is left alone.
- If the file is no longer the one you opened when you save, KoeCode tells you and you choose: **Overwrite** or **Keep editing**. It also asks when you close a file with unsaved changes and, on a computer, when you quit the app with any left in a session.

::: mac ios
- PDFs, Office documents (Word, Excel, PowerPoint) and iWork documents (Pages, Numbers, Keynote), videos, audio files and large images show in their tab, even when the engine is on another computer. You can look at them, not edit them.
- PDFs have zoom (with a pinch, the trackpad or the buttons; **Fit** shows the whole page), the page you are on with a field to go to another, and text search. On the Mac, the pages' thumbnails are on the left.
- A large file downloads from the engine before it shows: a bar shows how far along it is and **Cancel** stops it. After a cancel, **Show preview** starts again.
:::

::: android
- PDFs, images, videos and audio files show inside the app, even when the engine is on another computer.
- Word, Excel, PowerPoint and other files the app cannot show offer **Open with…**: tap it and the file downloads so you can open it with another app on the phone.
- While it downloads, a bar shows how far along it is and **Cancel** stops it. If it fails or you cancel it, **Retry** starts again.
- If the file changes on the engine while it downloads, the download starts again. If it keeps changing, it stops and tells you.
:::

::: desktop
- PDFs open in the tab, page under page, with the same zoom as images. Videos and audio play in the tab with their controls.
- Word, Excel, PowerPoint and other files the window cannot show offer **Open with default app**.
- With an engine on another computer, the file comes to a temporary copy first: a large one shows its progress with **Cancel**. The copy is deleted when you close its tab.
:::

::: mac desktop
- When the engine is on this computer, the context menu also opens the file with its default app and shows it in the file manager.
:::

> **Tip:** ask the agent to show you a file: it can open it right at the line you care about, on the device you're talking to it from, or on the engine's computer if that device can't show it. If the file is outside the project folder, you can read, edit and save it too: the session reaches that file and no other in its folder, until the session is deleted or the engine restarts. After that, ask the agent to open it again.

## Reviewing changes in Git

The **Git** tab shows the changes in two groups, the ones staged for the commit and the rest (new files carry a **U**), with each file's diff. You can:

- **Stage** or unstage a file, or everything at once.
- **Discard** a file's changes or all of them, and delete new files.
- Edit your working copy's side of the diff and save it.
- Jump to the next or previous change.
- Pick the repository when the folder has several, and narrow the scope or see the whole repository.

## Making a commit

1. Stage the files you want (**Staged Changes**).
2. Write the message in **Commit message**, at the foot of the list of changes.
3. Press **Commit**. If the engine refuses it, you see its reason in red and the message stays so you can fix it.

::: desktop
**Ctrl+Enter** in the message commits too.
:::

The status bar shows the branch and the lines added and removed. With several repositories, a menu lists them with their branch, and choosing one opens Git on it.

> **Note:** no branch switching and no history. Ask the agent ("create a branch for this") or use the **Shell** tab.

::: ios android
## On a phone

**Files** opens the explorer full screen. Tap folders to go into them and a file to see it at full width; the back button takes you to the tree and **Close** to the chat, with whatever you were typing.

**Git** opens full screen too, with the **Staged Changes** and **Changes** groups and the commit at the foot:

- Swipe a file to **Stage**, **Unstage** or **Discard changes** (discarding or deleting asks you to confirm).
- Tap a file to see its diff in one column, with lines wrapped to the width.
- If the folder has several repositories, pick one at the top.
:::

::: ios
On iPhone, ![](sf:doc.text) goes back to the open file.
:::
