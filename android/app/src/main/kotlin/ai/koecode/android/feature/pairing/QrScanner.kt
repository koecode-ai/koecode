// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.android.common.openAppSettings
import androidx.activity.compose.LocalActivity
import androidx.lifecycle.compose.LifecycleResumeEffect

import ai.koecode.android.R
import ai.koecode.connection.engine.PairingLink
import android.util.Size
import androidx.camera.core.Camera
import androidx.camera.core.FocusMeteringAction
import androidx.camera.core.MeteringPointFactory
import androidx.camera.core.resolutionselector.AspectRatioStrategy
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.ui.input.pointer.pointerInput
import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.material.icons.filled.NoPhotography
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import zxingcpp.BarcodeReader

/**
 * The QR scanner of the pairing screen: CameraX frames read by zxing-cpp, no
 * Google services. Calls [onLink] once, with the first `koecode://pair` link it reads; other codes
 * are ignored. Asks for the camera permission first; without it, says so (the link can be pasted).
 */
@Composable
fun QrScanner(onLink: (String) -> Unit, paste: () -> Unit) {
    val context = LocalContext.current
    var granted by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val activity = LocalActivity.current
    var denied by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf(false) }
    fun canAskAgain() = activity?.shouldShowRequestPermissionRationale(Manifest.permission.CAMERA) == true
    var retry by remember { mutableStateOf(canAskAgain()) }
    LifecycleResumeEffect(context) {
        retry = canAskAgain()
        granted = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        onPauseOrDispose { }
    }
    val request = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        granted = ok
        denied = !ok
        retry = !ok && canAskAgain()
    }
    LaunchedEffect(Unit) {
        if (!granted && !denied) request.launch(Manifest.permission.CAMERA)
    }

    when {
        granted -> {
            CameraPreview(onLink)
            Text(stringResource(R.string.pairing_qr_message))
        }
        denied -> CameraDenied(retry, {
            if (retry) request.launch(Manifest.permission.CAMERA) else context.openAppSettings()
        }, paste)
    }
}

@Composable
internal fun CameraDenied(retry: Boolean, action: () -> Unit, paste: () -> Unit) {
    PairResult(androidx.compose.material.icons.Icons.Filled.NoPhotography, stringResource(R.string.welcome_camera),
        if (retry) R.string.welcome_camera_allow else R.string.welcome_camera_settings,
        if (retry) R.string.pairing_camera_allow else R.string.open_settings, action, R.string.welcome_connect_paste, paste)
}

internal fun qrAnalysis() = ImageAnalysis.Builder()
    .setResolutionSelector(
        ResolutionSelector.Builder()
            .setAspectRatioStrategy(AspectRatioStrategy.RATIO_16_9_FALLBACK_AUTO_STRATEGY)
            .setResolutionStrategy(
                ResolutionStrategy(Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER)
            )
            .build()
    )
    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
    .build()

internal fun Modifier.tapToFocus(factory: MeteringPointFactory, focus: (FocusMeteringAction) -> Unit) =
    pointerInput(factory, focus) {
        detectTapGestures { tap ->
            val point = factory.createPoint(tap.x, tap.y)
            focus(FocusMeteringAction.Builder(point, FocusMeteringAction.FLAG_AF).build())
        }
    }

@Composable
private fun CameraPreview(onLink: (String) -> Unit) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOnLink by rememberUpdatedState(onLink)
    val previewView = remember { PreviewView(context).apply { scaleType = PreviewView.ScaleType.FILL_CENTER } }

    var camera by remember { mutableStateOf<Camera?>(null) }
    DisposableEffect(lifecycleOwner) {
        val executor = Executors.newSingleThreadExecutor()
        val reader = BarcodeReader().apply { options.formats = setOf(BarcodeReader.Format.QR_CODE) }
        val found = AtomicBoolean(false)
        val analysis = qrAnalysis()
            .also {
                it.setAnalyzer(executor) { image ->
                    image.use { frame ->
                        if (found.get()) return@use
                        val link = runCatching { reader.read(frame) }.getOrDefault(emptyList())
                            .mapNotNull { result -> result.text }
                            .firstOrNull { text -> PairingLink.parseOrNull(text) != null }
                        if (link != null && found.compareAndSet(false, true)) {
                            ContextCompat.getMainExecutor(context).execute { currentOnLink(link) }
                        }
                    }
                }
            }
        val preview = Preview.Builder().build().also { it.surfaceProvider = previewView.surfaceProvider }
        val future = ProcessCameraProvider.getInstance(context)
        var provider: ProcessCameraProvider? = null
        var disposed = false
        future.addListener({
            // The scanner may have left before the camera was ready: then it is not bound at all.
            if (disposed) return@addListener
            val cameras = runCatching { future.get() }.getOrNull() ?: return@addListener
            provider = cameras
            runCatching {
                cameras.unbindAll()
                camera = cameras.bindToLifecycle(lifecycleOwner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
            }
        }, ContextCompat.getMainExecutor(context))

        onDispose {
            disposed = true
            camera = null
            provider?.unbind(preview, analysis)
            analysis.clearAnalyzer()
            executor.shutdown()
        }
    }

    AndroidView(
        factory = { previewView },
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(1f)
            .clip(RoundedCornerShape(16.dp))
            .tapToFocus(previewView.meteringPointFactory) { action ->
                camera?.let {
                    if (it.cameraInfo.isFocusMeteringSupported(action)) it.cameraControl.startFocusAndMetering(action)
                }
            },
    )
}
