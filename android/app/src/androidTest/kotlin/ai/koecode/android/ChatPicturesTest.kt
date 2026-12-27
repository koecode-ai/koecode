// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.*
import ai.koecode.testtags.ChatTestTags
import ai.koecode.koewire.ChatImage
import ai.koecode.koewire.ChatImageResult
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.ui.theme.KoeCodeTheme
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.net.Uri
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.material3.Surface
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.lang.reflect.Proxy
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import org.junit.Rule
import org.junit.Test

class ChatPicturesTest {
    @get:Rule val compose = createComposeRule()

    @Test fun transparentImageUsesWhiteMatte() {
        val transparent = Bitmap.createBitmap(1024, 1024, Bitmap.Config.ARGB_8888)
        val bytes = transparent.jpeg(4000).data
        val decoded = android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
        check(decoded.width < transparent.width)
        check(android.graphics.Color.red(decoded.getPixel(0, 0)) > 245)
    }

    @Test fun restoreOnlyTextIntoAFreshEditorAndKeepTypingAfterSend() {
        val scope = MainScope()
        val ref = SessionRef("e", "s")
        val actions = Proxy.newProxyInstance(ChatActions::class.java.classLoader, arrayOf(ChatActions::class.java)) { _, _, _ ->
            error("Unexpected engine call")
        } as ChatActions
        val restoration = StateRestorationTester(compose)
        var pictures = ChatPictures(ref, actions, scope)
        try {
            restoration.setContent { rememberDraftEditor(pictures) }
            compose.runOnIdle {
                pictures.editor.setTextAndPlaceCursorAtEnd("caption")
                pictures = ChatPictures(ref, actions, scope)
            }
            restoration.emulateSavedInstanceStateRestore()
            compose.runOnIdle {
                check(pictures.editor.text.toString() == "caption")
                pictures.editor.setTextAndPlaceCursorAtEnd("captionnew")
                pictures.editor.removeSentPrefix("caption")
                check(pictures.editor.text.toString() == "new")
                pictures.editor.removeSentPrefix("caption")
                check(pictures.editor.text.toString() == "new")
            }
        } finally { scope.cancel() }
    }

    @Test fun clipboardAndImeInsertThroughFocusedEditor() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val file = File(context.cacheDir, "viewer/test-chat.png")
        file.parentFile!!.mkdirs()
        file.outputStream().use { Bitmap.createBitmap(64, 64, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, it) }
        val uri = androidx.core.content.FileProvider.getUriForFile(context, context.packageName + ".viewer", file)
        val scope = MainScope()
        val ref = SessionRef("e", "s")
        val actions = Proxy.newProxyInstance(ChatActions::class.java.classLoader, arrayOf(ChatActions::class.java)) { _, _, _ ->
            error("Unexpected engine call")
        } as ChatActions
        val pictures = ChatPictures(ref, actions, scope)
        var visible by mutableStateOf(true)
        lateinit var view: android.view.View
        compose.setContent {
            view = androidx.compose.ui.platform.LocalView.current
            KoeCodeTheme(darkTheme = false) {
                if (visible) ChatBar(ref, null, false, {}, field = ChatBarField(pictures.editor.text.toString(), {}, true, {}, pictures, true, true))
            }
        }
        try {
            val input = compose.onNodeWithTag(ChatTestTags.INPUT)
            input.performClick()
            val clip = android.content.ClipData.newUri(context.contentResolver, "photo", uri)
            clip.addItem(android.content.ClipData.Item("test-chat.png"))
            compose.runOnIdle { context.getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(clip) }
            input.performKeyInput {
                keyDown(androidx.compose.ui.input.key.Key.CtrlLeft)
                pressKey(androidx.compose.ui.input.key.Key.V)
                keyUp(androidx.compose.ui.input.key.Key.CtrlLeft)
            }
            compose.waitUntil(5000) { pictures.draft.size == 1 }
            compose.runOnIdle {
                val info = android.view.inputmethod.EditorInfo()
                val connection = checkNotNull(view.onCreateInputConnection(info))
                check(!info.contentMimeTypes.isNullOrEmpty())
                check(connection.commitContent(android.view.inputmethod.InputContentInfo(uri, clip.description, null), 0, null))
            }
            compose.waitUntil(5000) { pictures.draft.size == 2 }
            input.assertIsFocused()
            check(pictures.editor.text.isEmpty())
            input.performTextInput("caption")
            compose.runOnIdle { visible = false }
            input.assertDoesNotExist()
            compose.runOnIdle { visible = true }
            input.assertTextContains("caption")
            compose.runOnIdle { check(pictures.draft.size == 2) }
        } finally {
            scope.cancel()
            file.delete()
        }
    }

    @Test fun attachmentStates() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val file = File(context.cacheDir, "sample.png")
        val bitmap = Bitmap.createBitmap(300, 150, Bitmap.Config.ARGB_8888)
        Canvas(bitmap).apply {
            drawColor(0xff19558f.toInt())
            drawCircle(210f, 52f, 27f, Paint().apply { color = 0xffffda85.toInt() })
            drawCircle(88f, 198f, 144f, Paint().apply { color = 0xff11253b.toInt() })
        }
        file.outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
        val bytes = file.readBytes()
        val ref = SessionRef("e", "s")
        val actions = Proxy.newProxyInstance(ChatActions::class.java.classLoader, arrayOf(ChatActions::class.java)) { _, method, args ->
            check(method.name == "image")
            val expired = args[1] == "expired"
            ChatImageResult(data = if (expired) byteArrayOf() else bytes, expired = expired)
        } as ChatActions
        val scope = MainScope()
        val pictures = ChatPictures(ref, actions, scope)
        var dark by mutableStateOf(false)
        var historyTaps = 0
        var state by mutableStateOf("empty")
        compose.setContent {
            KoeCodeTheme(darkTheme = dark) {
                Surface(Modifier.fillMaxSize()) {
                    PictureLayer(pictures, true, Modifier.systemBarsPadding()) { anchor ->
                        Spacer(Modifier.weight(1f).fillMaxWidth().clickable { historyTaps++ })
                        CompositionLocalProvider(LocalPictures provides pictures) {
                            if (state == "sent" || state == "expired") {
                                val item = ChatEntry.User("m", "s", 1, 1, "", false, ChatEntry.Delivery.Delivered, null,
                                    images = listOf(ChatImage(state, "image/png", bytes.size.toLong())))
                                key(state) { UserMessage(item, true, {}, Modifier.padding(12.dp)) }
                            }
                            ChatBar(ref, null, false, {}, field = ChatBarField("", {}, true, {}, pictures, true, true, anchor))
                        }
                    }
                }
            }
        }
        try {
            for (mode in listOf("light", "dark")) {
                val input = compose.onNodeWithTag(ChatTestTags.INPUT)
                val baseline = input.fetchSemanticsNode().boundsInRoot
                for (name in listOf("empty", "one", "many", "sent", "expired")) {
                    compose.runOnIdle {
                        dark = mode == "dark"
                        state = name
                        if (name == "one" || name == "many") {
                            pictures.add(context.contentResolver, List(if (name == "one") 1 else 2) { Uri.fromFile(file) })
                        }
                        if (name == "sent") while (pictures.draft.isNotEmpty()) pictures.remove(0)
                    }
                    compose.waitUntil(10000) { !pictures.busy }
                    compose.runOnIdle {
                        check(pictures.error == 0)
                        if (name == "many") check(pictures.draft.size == 3)
                    }
                    compose.waitForIdle()
                    Thread.sleep(250)
                    if (name == "one" || name == "many") {
                        check(input.fetchSemanticsNode().boundsInRoot == baseline)
                        val photo = compose.onNodeWithContentDescription(context.getString(R.string.chat_image_open_at, 1))
                        val bounds = photo.fetchSemanticsNode().boundsInRoot
                        check(bounds.width == bounds.height && bounds.bottom < baseline.top)
                    }
                    File(context.cacheDir, "chat-image-$name-$mode.png").outputStream().use {
                        compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it)
                    }
                    if (name == "many") {
                        val original = pictures.draft
                        val second = context.getString(R.string.chat_image_open_at, 2)
                        val firstBounds = compose.onNodeWithContentDescription(context.getString(R.string.chat_image_open_at, 1))
                            .fetchSemanticsNode().boundsInRoot
                        val secondBounds = compose.onNodeWithContentDescription(second).fetchSemanticsNode().boundsInRoot
                        val before = historyTaps
                        compose.onRoot().performTouchInput {
                            click(firstBounds.center.copy(x = (firstBounds.right + secondBounds.left) / 2))
                        }
                        compose.runOnIdle { check(historyTaps == before + 1) }
                        compose.onNodeWithContentDescription(second).assertHasClickAction().performTouchInput { click(center) }
                        compose.onNodeWithContentDescription(context.getString(R.string.close)).performClick()
                        compose.runOnIdle { check(pictures.draft === original) }
                        compose.onNodeWithContentDescription(second).performClick()
                        compose.onNodeWithText(context.getString(R.string.chat_image_remove_from_message)).performClick()
                        compose.onNode(isDialog()).assertDoesNotExist()
                        compose.runOnIdle {
                            check(pictures.draft.size == 2)
                            check(pictures.draft[0] === original[0] && pictures.draft[1] === original[2])
                        }
                        compose.onNodeWithContentDescription(context.getString(R.string.chat_image_remove_at, 1))
                            .performTouchInput { click(center) }
                        compose.runOnIdle { check(pictures.draft.single() === original[2]) }
                        compose.runOnIdle {
                            pictures.add(context.contentResolver, List(15) { Uri.fromFile(file) })
                        }
                        compose.waitUntil(10000) { !pictures.busy }
                        val first = compose.onNodeWithContentDescription(context.getString(R.string.chat_image_open_at, 1))
                        compose.onRoot().performTouchInput {
                            swipe(secondBounds.center, secondBounds.center.copy(x = 0f))
                        }
                        first.assertIsNotDisplayed()
                    }
                }
            }
        } finally {
            scope.cancel()
            file.delete()
        }
    }
}
