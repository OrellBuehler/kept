package ch.orellbuehler.kept.ui.bills

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import android.util.Log
import android.util.Size
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.compose.CameraXViewfinder
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.CameraState
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.SessionConfig
import androidx.camera.core.SurfaceRequest
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.lifecycle.awaitInstance
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FlashOff
import androidx.compose.material.icons.outlined.FlashOn
import androidx.compose.material.icons.outlined.NoPhotography
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.Observer
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.asExecutor
import kotlinx.coroutines.channels.Channel

fun Context.hasCamera(): Boolean = packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)

fun Context.mayUseCamera(): Boolean =
    ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

private enum class CameraAccess { Asking, Ready, Denied, Unavailable }

/** Reads QR codes with the camera until the first one of a Swiss QR-bill, which goes to [onCode]. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BillCodeScanner(
    onCode: (String) -> Unit,
    onClose: () -> Unit,
) {
    val context = LocalContext.current
    var access by remember { mutableStateOf(if (context.mayUseCamera()) CameraAccess.Ready else CameraAccess.Asking) }
    var asked by rememberSaveable { mutableStateOf(false) }
    var camera by remember { mutableStateOf<Camera?>(null) }
    var light by remember { mutableStateOf(false) }
    var otherCode by remember { mutableStateOf(false) }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            access = if (granted) CameraAccess.Ready else CameraAccess.Denied
        }
    LaunchedEffect(Unit) {
        if (access == CameraAccess.Asking && !asked) {
            asked = true
            permission.launch(Manifest.permission.CAMERA)
        }
    }
    // Back from the settings, where it can be allowed.
    LifecycleResumeEffect(Unit) {
        if (access == CameraAccess.Denied && context.mayUseCamera()) access = CameraAccess.Ready
        onPauseOrDispose {}
    }
    BackHandler(onBack = onClose)
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.bills_scan_code)) },
                navigationIcon = {
                    IconButton(onClick = onClose) { Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.cancel)) }
                },
                actions = {
                    camera?.takeIf { it.cameraInfo.hasFlashUnit() }?.let {
                        IconButton(onClick = {
                            light = !light
                            it.cameraControl.enableTorch(light)
                        }) {
                            Icon(
                                if (light) Icons.Outlined.FlashOff else Icons.Outlined.FlashOn,
                                contentDescription =
                                    stringResource(
                                        if (light) R.string.bills_scan_light_off else R.string.bills_scan_light_on,
                                    ),
                            )
                        }
                    }
                },
            )
        },
    ) { inner ->
        val modifier = Modifier.padding(inner)
        when (access) {
            CameraAccess.Asking -> Box(modifier.fillMaxSize())
            CameraAccess.Denied ->
                MessagePane(
                    icon = Icons.Outlined.NoPhotography,
                    title = stringResource(R.string.bills_scan_no_access),
                    text = stringResource(R.string.bills_scan_no_access_text),
                    modifier = modifier,
                    action = stringResource(R.string.bills_scan_open_settings),
                    onAction = { context.openAppSettings() },
                )
            CameraAccess.Unavailable ->
                MessagePane(
                    icon = Icons.Outlined.NoPhotography,
                    title = stringResource(R.string.bills_scan_unavailable),
                    text = stringResource(R.string.bills_scan_unavailable_text),
                    modifier = modifier,
                )
            CameraAccess.Ready ->
                Column(modifier.fillMaxSize()) {
                    CodeCamera(
                        onCode = onCode,
                        onOtherCode = { otherCode = true },
                        onReady = { camera = it },
                        onUnavailable = {
                            camera = null
                            access = CameraAccess.Unavailable
                        },
                        modifier = Modifier.weight(1f),
                    )
                    ScanHelp(otherCode)
                }
        }
    }
}

@Composable
private fun ScanHelp(otherCode: Boolean) {
    Column(
        Modifier.fillMaxWidth().padding(16.dp).semantics { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(stringResource(R.string.bills_scan_help), style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center)
        if (otherCode) {
            Text(
                stringResource(R.string.bills_scan_other_code),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.kept.warning,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun CodeCamera(
    onCode: (String) -> Unit,
    onOtherCode: () -> Unit,
    onReady: (Camera) -> Unit,
    onUnavailable: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current.applicationContext
    val owner = LocalLifecycleOwner.current
    val haptics = LocalHapticFeedback.current
    val currentOnCode by rememberUpdatedState(onCode)
    val currentOnOtherCode by rememberUpdatedState(onOtherCode)
    val currentOnReady by rememberUpdatedState(onReady)
    val currentOnUnavailable by rememberUpdatedState(onUnavailable)
    var request by remember { mutableStateOf<SurfaceRequest?>(null) }
    LaunchedEffect(owner) {
        try {
            scanCodes(context, owner, { request = it }, { currentOnReady(it) }, { currentOnUnavailable() }) { payload ->
                val bill = isSwissQrBill(payload)
                if (bill) {
                    haptics.performHapticFeedback(HapticFeedbackType.Confirm)
                    currentOnCode(payload)
                } else {
                    currentOnOtherCode()
                }
                bill
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // Another app has the camera, or the phone does not let it be used.
            Log.w("BillCodeScanner", "the camera could not be opened: ${e.javaClass.simpleName}")
            currentOnUnavailable()
        }
    }
    Box(modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        request?.let { CameraXViewfinder(it, Modifier.fillMaxSize(), isTapToFocusEnabled = true, isPinchToZoomEnabled = true) }
        Box(Modifier.size(260.dp).border(2.dp, Color.White, RoundedCornerShape(16.dp)))
    }
}

/** Hands every code the camera sees to [onFound] until that returns true. */
private suspend fun scanCodes(
    context: Context,
    owner: LifecycleOwner,
    onSurface: (SurfaceRequest) -> Unit,
    onReady: (Camera) -> Unit,
    onFailed: () -> Unit,
    onFound: (String) -> Boolean,
) {
    val provider = ProcessCameraProvider.awaitInstance(context)
    val found = Channel<String>(Channel.CONFLATED)
    val executor = Dispatchers.Default.limitedParallelism(1).asExecutor()
    val preview = Preview.Builder().build().apply { setSurfaceProvider(onSurface) }
    val analysis =
        ImageAnalysis
            .Builder()
            .setResolutionSelector(
                ResolutionSelector
                    .Builder()
                    .setResolutionStrategy(
                        ResolutionStrategy(Size(1920, 1080), ResolutionStrategy.FALLBACK_RULE_CLOSEST_LOWER_THEN_HIGHER),
                    ).build(),
            ).setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
            .build()
            .apply { setAnalyzer(executor, CodeAnalyzer { found.trySend(it) }) }
    val session = SessionConfig(preview, analysis)
    val failure = Observer<CameraState> { if (it.error?.type == CameraState.ErrorType.CRITICAL) onFailed() }
    var camera: Camera? = null
    try {
        val back = CameraSelector.DEFAULT_BACK_CAMERA
        val selector = if (provider.hasCamera(back)) back else CameraSelector.DEFAULT_FRONT_CAMERA
        camera = provider.bindToLifecycle(owner, selector, session)
        camera.cameraInfo.cameraState.observe(owner, failure)
        onReady(camera)
        for (payload in found) if (onFound(payload)) break
    } finally {
        camera?.cameraInfo?.cameraState?.removeObserver(failure)
        provider.unbind(session)
        analysis.clearAnalyzer()
    }
}

private class CodeAnalyzer(
    private val onFound: (String) -> Unit,
) : ImageAnalysis.Analyzer {
    private val finder = QrCodeFinder()
    private var luminance = ByteArray(0)

    override fun analyze(image: ImageProxy) {
        image.use {
            val plane = it.planes[0]
            val size = plane.rowStride * it.height
            if (luminance.size != size) luminance = ByteArray(size)
            val buffer = plane.buffer
            buffer.get(luminance, 0, minOf(size, buffer.remaining()))
            finder.find(GreyFrame(luminance, plane.rowStride, it.width, it.height))?.let(onFound)
        }
    }
}

private fun Context.openAppSettings() {
    startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", packageName, null)))
}
