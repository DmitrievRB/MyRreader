package com.myreader.app.sync

import androidx.activity.result.IntentSenderRequest
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.sync.transport.SyncProfileStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

@Composable
internal fun SyncWizardStep2Google(
    app: MyReaderApplication,
    selectedTransport: String,
    status: DriveSyncStatus,
    authBusy: Boolean,
    clientIdInput: String,
    clientSecretInput: String,
    showCredsEditor: Boolean,
    onAuthBusyChange: (Boolean) -> Unit,
    onPendingMigrateAfterAuthChange: (Boolean) -> Unit,
    onClientIdChange: (String) -> Unit,
    onClientSecretChange: (String) -> Unit,
    onShowCredsEditorChange: (Boolean) -> Unit,
    onLaunchGdriveConsent: (IntentSenderRequest) -> Unit,
    onPickCredentialsJson: () -> Unit,
    onSelectTransport: (String) -> Unit,
    onNoticeTextChange: (String?) -> Unit,
    onNoticeErrorChange: (Boolean) -> Unit,
    onError: (SyncUiError?) -> Unit,
    onProbeStep: () -> Unit,
    scope: CoroutineScope,
) {
    if (selectedTransport == SyncProfileStore.TRANSPORT_GDRIVE) {
        val gmsAvailable = remember { app.container.googleDriveAuthGis.isPlayServicesAvailable() }
        val pubStatus = app.container.googleDriveAuthGis.status()
        Card(
            colors = CardDefaults.cardColors(containerColor = Color.White),
            border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
        ) {
            Column(
                modifier = Modifier.padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("Подключение Google Drive", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                Text(
                    text = SyncWizardState.GDRIVE_FILE_SCOPE_NOTE,
                    color = SheetMuted,
                    fontSize = 12.5.sp,
                )

                if (!gmsAvailable) {
                    Card(
                        colors = CardDefaults.cardColors(containerColor = Color(0xFFFDF3E7)),
                        border = BorderStroke(1.dp, WarnAmber.copy(alpha = 0.5f)),
                    ) {
                        Column(
                            modifier = Modifier.padding(10.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = SyncWizardState.GMS_UNAVAILABLE_NOTE,
                                color = WarnAmber,
                                fontSize = 12.5.sp,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Button(
                                    onClick = { onSelectTransport(SyncProfileStore.TRANSPORT_YANDEX) },
                                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                                ) {
                                    Text("Яндекс Диск", fontSize = 12.sp)
                                }
                                OutlinedButton(
                                    onClick = { onSelectTransport(SyncProfileStore.TRANSPORT_DIRECT) },
                                ) {
                                    Text("По Wi-Fi", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                                }
                            }
                        }
                    }
                } else {
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Button(
                            enabled = !authBusy,
                            onClick = {
                                onAuthBusyChange(true)
                                onPendingMigrateAfterAuthChange(false)
                                onNoticeTextChange(null)
                                onError(null)
                                scope.launch {
                                    runCatching {
                                        app.container.googleDriveAuthGis.authorizeInteractive()
                                    }.onSuccess { outcome ->
                                        when (outcome) {
                                            is GisAuthorizationOutcome.AccessToken -> {
                                                app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_GDRIVE)
                                                runCatching { app.container.syncCoordinator.ensurePublicDriveFolderAndRefresh() }
                                                onAuthBusyChange(false)
                                                onProbeStep()
                                            }
                                            is GisAuthorizationOutcome.ResolutionRequired -> {
                                                onLaunchGdriveConsent(
                                                    IntentSenderRequest.Builder(outcome.intentSender).build()
                                                )
                                            }
                                        }
                                    }.onFailure { err ->
                                        onAuthBusyChange(false)
                                        if (err is GmsUnavailableException) {
                                            onNoticeTextChange(SyncWizardState.GMS_UNAVAILABLE_NOTE)
                                            onNoticeErrorChange(true)
                                        } else {
                                            onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_GDRIVE))
                                        }
                                    }
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                        ) {
                            Text(
                                when {
                                    authBusy -> "Ожидаем подтверждение…"
                                    pubStatus.connected -> "Сменить аккаунт"
                                    else -> "Войти через Google"
                                },
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        if (pubStatus.connected && !authBusy) {
                            OutlinedButton(onClick = onProbeStep) {
                                Text("Проверить →", color = Color(0xFF7A5A2B))
                            }
                        }
                    }
                }

                TextButton(
                    onClick = { onSelectTransport(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY) },
                ) {
                    Text(
                        "Расширенный режим (свой ключ и выбор папки)",
                        color = SheetMuted,
                        fontSize = 12.sp,
                    )
                }
            }
        }
    } else {
        // Google Drive (gdrive_legacy)
        Card(
            colors = CardDefaults.cardColors(containerColor = Color.White),
            border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
        ) {
            Column(
                modifier = Modifier.padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("Подключение Google Drive", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                Text(
                    text = "Удобно, если вы уже используете аккаунт Google на телефоне.",
                    color = SheetMuted,
                    fontSize = 12.5.sp,
                )

                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (authBusy) {
                        OutlinedButton(
                            onClick = {
                                app.container.driveClient.cancelAuth()
                                onAuthBusyChange(false)
                            },
                        ) {
                            Text("Отменить вход", color = ErrRed)
                        }
                    } else {
                        Button(
                            enabled = status.hasCredentials,
                            onClick = {
                                onAuthBusyChange(true)
                                onNoticeTextChange(null)
                                onError(null)
                                scope.launch {
                                    runCatching {
                                        app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY)
                                        app.container.driveClient.connect(forceAccountSelect = status.needsReconnect)
                                    }.onSuccess {
                                        onAuthBusyChange(false)
                                        app.container.syncCoordinator.refreshStatus()
                                        onProbeStep()
                                    }.onFailure { err ->
                                        onAuthBusyChange(false)
                                        onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_GDRIVE_LEGACY))
                                    }
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                        ) {
                            Text(
                                if (status.connected) "Сменить аккаунт" else "Войти через Google",
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        if (status.connected) {
                            OutlinedButton(onClick = onProbeStep) {
                                Text("Проверить →", color = Color(0xFF7A5A2B))
                            }
                        }
                    }
                }

                if (!status.hasCredentials || showCredsEditor) {
                    OutlinedButton(
                        onClick = onPickCredentialsJson,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text("Выбрать файл ключа с компьютера", color = Color(0xFF7A5A2B))
                    }
                    OutlinedTextField(
                        value = clientIdInput,
                        onValueChange = onClientIdChange,
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text("Идентификатор приложения") },
                    )
                    OutlinedTextField(
                        value = clientSecretInput,
                        onValueChange = onClientSecretChange,
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text("Секрет приложения (опционально)") },
                    )
                    Button(
                        onClick = {
                            runCatching {
                                app.container.driveClient.saveCredentials(clientIdInput, clientSecretInput)
                            }.onSuccess {
                                app.container.syncCoordinator.refreshStatus()
                                onShowCredsEditorChange(false)
                                onNoticeTextChange("Ключи сохранены")
                                onNoticeErrorChange(false)
                            }.onFailure { err ->
                                onNoticeTextChange(err.message ?: "Ошибка сохранения")
                                onNoticeErrorChange(true)
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                    ) {
                        Text("Сохранить ключи")
                    }
                } else {
                    TextButton(
                        onClick = { onShowCredsEditorChange(true) },
                        contentPadding = PaddingValues(0.dp),
                    ) {
                        Text("Изменить файл ключа…", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                    }
                }
            }
        }
    }
}
