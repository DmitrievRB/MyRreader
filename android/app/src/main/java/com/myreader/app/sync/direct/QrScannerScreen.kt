package com.myreader.app.sync.direct

import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import kotlinx.serialization.json.Json
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

private val qrJson = Json { ignoreUnknownKeys = true }

/**
 * Minimal GMS-free QR scanner built with CameraX + `com.google.zxing:core`.
 */
@Composable
fun QrScannerPanel(
    onQrScanned: (DirectPairingQrPayload) -> Unit,
    onClose: () -> Unit,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val executor = remember { Executors.newSingleThreadExecutor() }
    val handled = remember { AtomicBoolean(false) }
    var scanError by remember { mutableStateOf<String?>(null) }

    DisposableEffect(Unit) {
        onDispose {
            executor.shutdownNow()
        }
    }

    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, Color(0xFFC9A25B).copy(alpha = 0.6f)),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Наведите камеру на QR-код с компьютера",
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 14.sp,
                    color = Color(0xFF24211E),
                )
                TextButton(onClick = onClose) {
                    Text("Отмена", color = Color(0xFF6B5D4D))
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(250.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(Color.Black),
                contentAlignment = Alignment.Center,
            ) {
                AndroidView(
                    modifier = Modifier.fillMaxSize(),
                    factory = { ctx ->
                        val previewView = PreviewView(ctx)
                        val cameraProviderFuture = ProcessCameraProvider.getInstance(ctx)
                        cameraProviderFuture.addListener({
                            runCatching {
                                val cameraProvider = cameraProviderFuture.get()
                                val preview = Preview.Builder().build().also {
                                    it.surfaceProvider = previewView.surfaceProvider
                                }
                                val analyzer = ImageAnalysis.Builder()
                                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                                    .build()
                                    .also { analysis ->
                                        analysis.setAnalyzer(executor, ZxingQrAnalyzer { raw ->
                                            if (handled.get()) return@ZxingQrAnalyzer
                                            val parsed = parsePairingQr(raw)
                                            if (parsed != null) {
                                                if (handled.compareAndSet(false, true)) {
                                                    previewView.post { onQrScanned(parsed) }
                                                }
                                            } else {
                                                previewView.post {
                                                    scanError = "Это не QR-код приложения «Источник»"
                                                }
                                            }
                                        })
                                    }

                                cameraProvider.unbindAll()
                                cameraProvider.bindToLifecycle(
                                    lifecycleOwner,
                                    CameraSelector.DEFAULT_BACK_CAMERA,
                                    preview,
                                    analyzer,
                                )
                            }.onFailure { err ->
                                scanError = err.message ?: "Не удалось открыть камеру"
                            }
                        }, ContextCompat.getMainExecutor(ctx))
                        previewView
                    },
                )

                Box(
                    modifier = Modifier
                        .size(168.dp)
                        .border(2.dp, Color(0xFFC9A25B), RoundedCornerShape(12.dp)),
                )
            }

            scanError?.let { msg ->
                Text(
                    text = msg,
                    color = Color(0xFFB3261E),
                    fontSize = 12.sp,
                )
            }
        }
    }
}

internal fun parsePairingQr(rawText: String): DirectPairingQrPayload? {
    val trimmed = rawText.trim()
    if (!trimmed.startsWith("{")) return null
    val payload = runCatching {
        qrJson.decodeFromString(DirectPairingQrPayload.serializer(), trimmed)
    }.getOrNull() ?: return null
    if (payload.v != 1 ||
        payload.ip.isBlank() ||
        payload.port <= 0 ||
        payload.pairToken.isBlank() ||
        payload.certFp.isBlank()
    ) {
        return null
    }
    return payload
}

private class ZxingQrAnalyzer(
    private val onDecoded: (String) -> Unit,
) : ImageAnalysis.Analyzer {

    private val reader = MultiFormatReader().apply {
        setHints(mapOf(DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE)))
    }

    override fun analyze(image: ImageProxy) {
        try {
            val plane = image.planes.firstOrNull() ?: return
            val buffer = plane.buffer
            val data = ByteArray(buffer.remaining())
            buffer.get(data)
            val width = image.width
            val height = image.height
            val rowStride = plane.rowStride

            val lumaData = if (rowStride == width) {
                data
            } else {
                ByteArray(width * height).also { out ->
                    for (row in 0 until height) {
                        val srcOffset = row * rowStride
                        if (srcOffset + width <= data.size) {
                            System.arraycopy(data, srcOffset, out, row * width, width)
                        }
                    }
                }
            }

            val source = PlanarYUVLuminanceSource(
                lumaData,
                width,
                height,
                0,
                0,
                width,
                height,
                false,
            )
            val bitmap = BinaryBitmap(HybridBinarizer(source))
            val result = reader.decodeWithState(bitmap)
            val text = result?.text?.trim().orEmpty()
            if (text.isNotEmpty()) {
                onDecoded(text)
            }
        } catch (_: Throwable) {
            // Frame without QR code; ignore cleanly.
        } finally {
            reader.reset()
            image.close()
        }
    }
}
