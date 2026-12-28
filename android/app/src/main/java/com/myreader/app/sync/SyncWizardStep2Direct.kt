package com.myreader.app.sync

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.myreader.app.MyReaderApplication
import com.myreader.app.sync.direct.PinnedTlsClient
import com.myreader.app.sync.direct.QrScannerPanel
import com.myreader.app.sync.direct.ServerTlsProbeResult
import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal fun SyncWizardStep2Direct(
    app: MyReaderApplication,
    syncProfile: SyncProfile,
    authBusy: Boolean,
    showQrScanner: Boolean,
    showManualDirect: Boolean,
    directHostInput: String,
    directPortInput: String,
    directCodeInput: String,
    directTofuProbe: ServerTlsProbeResult?,
    directTimeoutHint: String?,
    onAuthBusyChange: (Boolean) -> Unit,
    onShowQrScannerChange: (Boolean) -> Unit,
    onShowManualDirectChange: (Boolean) -> Unit,
    onDirectHostChange: (String) -> Unit,
    onDirectPortChange: (String) -> Unit,
    onDirectCodeChange: (String) -> Unit,
    onDirectTofuProbeChange: (ServerTlsProbeResult?) -> Unit,
    onDirectTimeoutHintChange: (String?) -> Unit,
    onRequestCameraPermission: () -> Unit,
    onError: (SyncUiError?) -> Unit,
    onProbeStep: () -> Unit,
    scope: CoroutineScope,
) {
    val context = LocalContext.current
    val dConfigured = app.container.directLanTransport.isConfigured()
    val dCfg = app.container.syncCoordinator.getDirectConfig()
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("Прямая связь по домашней сети Wi-Fi", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
            Text(
                text = "Синхронизация работает, когда компьютер включён, «Источник» запущен и оба устройства находятся в одной домашней Wi-Fi сети.",
                color = SheetMuted,
                fontSize = 12.5.sp,
            )

            if (dConfigured && dCfg != null) {
                Text(
                    text = "Подключено: ${dCfg.deviceName.ifBlank { "Компьютер" }} (${dCfg.host}:${dCfg.port})",
                    color = OkGreen,
                    fontSize = 12.5.sp,
                    fontWeight = FontWeight.Medium,
                )
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Button(
                    enabled = !authBusy,
                    onClick = {
                        onDirectTimeoutHintChange(null)
                        val granted = ContextCompat.checkSelfPermission(
                            context,
                            Manifest.permission.CAMERA,
                        ) == PackageManager.PERMISSION_GRANTED
                        if (granted) {
                            onShowQrScannerChange(!showQrScanner)
                        } else {
                            onRequestCameraPermission()
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                ) {
                    Text(if (showQrScanner) "Скрыть камеру" else "Сканировать QR-код", fontWeight = FontWeight.SemiBold)
                }

                OutlinedButton(
                    enabled = !authBusy,
                    onClick = {
                        onShowManualDirectChange(!showManualDirect)
                        onDirectTimeoutHintChange(null)
                    },
                ) {
                    Text("Ввести код вручную", color = Color(0xFF7A5A2B))
                }
            }

            if (dConfigured) {
                OutlinedButton(
                    enabled = !authBusy,
                    onClick = onProbeStep,
                ) {
                    Text("Проверить связь →", color = Color(0xFF7A5A2B))
                }
            }

            if (showQrScanner) {
                QrScannerPanel(
                    onClose = { onShowQrScannerChange(false) },
                    onQrScanned = { qrPayload ->
                        onShowQrScannerChange(false)
                        onAuthBusyChange(true)
                        onDirectTimeoutHintChange(null)
                        onError(null)
                        scope.launch {
                            runCatching {
                                val phoneName = "${Build.MANUFACTURER} ${Build.MODEL}".trim()
                                app.container.directLanTransport.pairWithQr(
                                    qr = qrPayload,
                                    clientDeviceId = syncProfile.deviceId,
                                    clientName = phoneName,
                                )
                                app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_DIRECT)
                            }.onSuccess {
                                onAuthBusyChange(false)
                                app.container.syncCoordinator.refreshStatus()
                                onProbeStep()
                            }.onFailure { err ->
                                onAuthBusyChange(false)
                                onDirectTimeoutHintChange("Если подключение не проходит за 10 с: проверьте Брандмауэр Windows, гостевую сеть и изоляцию клиентов на роутере.")
                                onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_DIRECT))
                            }
                        }
                    },
                )
            }

            if (showManualDirect) {
                OutlinedTextField(
                    value = directHostInput,
                    onValueChange = {
                        onDirectHostChange(it)
                        onDirectTofuProbeChange(null)
                    },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    label = { Text("Адрес компьютера (например, 192.168.1.42)") },
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = directPortInput,
                        onValueChange = {
                            onDirectPortChange(it)
                            onDirectTofuProbeChange(null)
                        },
                        modifier = Modifier.weight(1f),
                        singleLine = true,
                        label = { Text("Порт") },
                    )
                    OutlinedTextField(
                        value = directCodeInput,
                        onValueChange = onDirectCodeChange,
                        modifier = Modifier.weight(1.4f),
                        singleLine = true,
                        label = { Text("6-значный код") },
                    )
                }

                if (directTofuProbe == null) {
                    Button(
                        enabled = !authBusy && directHostInput.isNotBlank() && directCodeInput.trim().length == 6,
                        onClick = {
                            val portNum = directPortInput.trim().toIntOrNull() ?: 48731
                            onAuthBusyChange(true)
                            onDirectTimeoutHintChange(null)
                            onError(null)
                            scope.launch {
                                runCatching {
                                    withContext(Dispatchers.IO) {
                                        PinnedTlsClient.probeServerTls(directHostInput.trim(), portNum)
                                    }
                                }.onSuccess { probe ->
                                    onAuthBusyChange(false)
                                    onDirectTofuProbeChange(probe)
                                }.onFailure { err ->
                                    onAuthBusyChange(false)
                                    onDirectTimeoutHintChange("Если подключение не проходит за 10 с: проверьте Брандмауэр Windows, гостевую сеть и изоляцию клиентов на роутере.")
                                    onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_DIRECT))
                                }
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                    ) {
                        Text(if (authBusy) "Поиск компьютера…" else "Сверить проверочный код")
                    }
                } else {
                    val tofu = directTofuProbe
                    Card(
                        colors = CardDefaults.cardColors(containerColor = Color(0xFFF5EFE3)),
                    ) {
                        Column(
                            modifier = Modifier.padding(10.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = "Сверьте этот код с экраном компьютера:",
                                fontSize = 12.sp,
                                color = SheetMuted,
                            )
                            Text(
                                text = tofu.sas,
                                fontSize = 18.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Monospace,
                                color = SheetInk,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Button(
                                    enabled = !authBusy,
                                    onClick = {
                                        val portNum = directPortInput.trim().toIntOrNull() ?: 48731
                                        onAuthBusyChange(true)
                                        scope.launch {
                                            runCatching {
                                                val phoneName = "${Build.MANUFACTURER} ${Build.MODEL}".trim()
                                                app.container.directLanTransport.pairWithCode(
                                                    host = directHostInput.trim(),
                                                    port = portNum,
                                                    code = directCodeInput.trim(),
                                                    expectedCertFp = tofu.certFp,
                                                    clientDeviceId = syncProfile.deviceId,
                                                    clientName = phoneName,
                                                )
                                                app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_DIRECT)
                                            }.onSuccess {
                                                onAuthBusyChange(false)
                                                onDirectTofuProbeChange(null)
                                                app.container.syncCoordinator.refreshStatus()
                                                onProbeStep()
                                            }.onFailure { err ->
                                                onAuthBusyChange(false)
                                                onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_DIRECT))
                                            }
                                        }
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                                ) {
                                    Text("Совпадает, подключить")
                                }
                                OutlinedButton(onClick = { onDirectTofuProbeChange(null) }) {
                                    Text("Отмена")
                                }
                            }
                        }
                    }
                }
            }

            directTimeoutHint?.let { hint ->
                Text(
                    text = hint,
                    color = WarnAmber,
                    fontSize = 12.sp,
                )
            }
        }
    }
}
