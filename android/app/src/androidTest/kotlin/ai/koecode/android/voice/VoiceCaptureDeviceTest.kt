// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.route.AudioInputSelection
import android.Manifest
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The Android capture pieces on a device: Silero VAD loads from the
 * assets through sherpa-onnx, and a capture chosen by [AndroidAudioRoutes] delivers 16 kHz frames from
 * the microphone (on the emulator, its virtual mic). The full pipeline with WAVs is VoicePipelineDeviceTest.
 */
@RunWith(AndroidJUnit4::class)
class VoiceCaptureDeviceTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext

    @Test
    fun sileroLoadsFromTheAssetsAndHearsNoSpeechInSilence() {
        SileroVad(context.assets).use { vad ->
            repeat(SILENT_FRAMES) { assertFalse(vad.isSpeech(ShortArray(Pcm.FRAME_SAMPLES))) }
            vad.reset()
        }
    }

    @Test
    fun theRoutesCaptureFramesFromTheMicrophone() {
        instrumentation.uiAutomation.grantRuntimePermission(context.packageName, Manifest.permission.RECORD_AUDIO)
        VoiceAudioGraph(context, MutableStateFlow(true), VoiceLogger.NONE).use { graph ->
            val routes = graph.routes
            assertTrue(routes.hasMicPermission())
            routes.setPreferredInput(AudioInputSelection.FirstAvailableBluetooth)
            val frames = AtomicInteger()
            val started = AtomicReference<Map<String, Any?>>()
            val failure = AtomicReference<Throwable>()
            val done = CountDownLatch(1)
            val capture = Thread {
                try {
                    routes.beginCapture().run(
                        isActive = { frames.get() < CAPTURED_FRAMES },
                        onStarted = started::set,
                        onFrame = { frame ->
                            check(frame.size == Pcm.FRAME_SAMPLES)
                            frames.incrementAndGet()
                        },
                    )
                } catch (e: Throwable) {
                    failure.set(e)
                } finally {
                    done.countDown()
                }
            }
            capture.start()
            assertTrue("the capture did not end", done.await(CAPTURE_TIMEOUT_S, TimeUnit.SECONDS))
            assertNull(failure.get())
            assertNotNull(started.get())
            assertEquals(Pcm.SAMPLE_RATE, started.get()["sample_rate"])
            assertEquals(CAPTURED_FRAMES, frames.get())
            routes.deactivateSession()
        }
    }

    private companion object {
        const val SILENT_FRAMES = 30
        const val CAPTURED_FRAMES = 20
        const val CAPTURE_TIMEOUT_S = 10L
    }
}
