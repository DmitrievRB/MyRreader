package com.myreader.app.sync

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.data.db.SyncEventEntity
import com.myreader.app.data.db.SyncQueueEntity
import com.myreader.app.data.model.SyncPreferences
import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
internal fun SyncWizardStep4Manage(
    app: MyReaderApplication,
    wizard: SyncWizardUiState,
    status: DriveSyncStatus,
    syncProfile: SyncProfile,
    syncProgress: SyncProgressState,
    prefs: SyncPreferences,
    events: List<SyncEventEntity>,
    queue: List<SyncQueueEntity>,
    syncBusy: Boolean,
    showAutoSyncPrefs: Boolean,
    onWizardChange: (SyncWizardUiState) -> Unit,
    onPrefsChange: (SyncPreferences) -> Unit,
    onSyncBusyChange: (Boolean) -> Unit,
    onShowAutoSyncPrefsChange: (Boolean) -> Unit,
    onNoticeTextChange: (String?) -> Unit,
    onNoticeErrorChange: (Boolean) -> Unit,
    onRunProbe: () -> Unit,
    scope: CoroutineScope,
    legacyDriveContent: @Composable () -> Unit,
) {
    val activeTitle = when (syncProfile.activeTransport) {
        SyncProfileStore.TRANSPORT_YANDEX,
        SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> "Яндекс Диск"
        SyncProfileStore.TRANSPORT_DIRECT -> "Прямая связь по Wi-Fi"
        SyncProfileStore.TRANSPORT_GDRIVE -> "Google Drive"
        SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> "Google Drive"
        else -> "Хранилище"
    }
    val lastSyncLabel = remember(syncProfile.lastSyncAt) {
        if (syncProfile.lastSyncAt > 0L) {
            val fmt = SimpleDateFormat("dd.MM HH:mm", Locale.getDefault())
            "Последняя синхронизация: ${fmt.format(Date(syncProfile.lastSyncAt))}"
        } else {
            "Синхронизация ещё не запускалась"
        }
    }

    // Active Transport Card
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.5f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(10.dp)
                                .clip(CircleShape)
                                .background(if (status.connected) OkGreen else WarnAmber),
                        )
                        Text(activeTitle, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                    }
                    Text(
                        text = if (queue.isNotEmpty()) "$lastSyncLabel • В очереди: ${queue.size}" else lastSyncLabel,
                        color = if (queue.isNotEmpty()) WarnAmber else SheetMuted,
                        fontSize = 12.sp,
                    )
                }
                Button(
                    enabled = !syncBusy && status.connected,
                    onClick = {
                        onSyncBusyChange(true)
                        onNoticeTextChange(null)
                        onWizardChange(wizard.copy(error = null))
                        scope.launch {
                            app.container.syncCoordinator.syncNow()
                                .onSuccess { sum ->
                                    onNoticeTextChange("Готово: ↓${sum.downloaded} кн., ↑${sum.uploaded} кн., ↙${sum.positionsPulled} ↗${sum.positionsPushed} поз.")
                                    onNoticeErrorChange(sum.errors.isNotEmpty())
                                }
                                .onFailure { err ->
                                    onWizardChange(
                                        wizard.copy(
                                            error = SyncWizardState.mapThrowable(err, syncProfile.activeTransport)
                                        )
                                    )
                                }
                            onSyncBusyChange(false)
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                ) {
                    Text(if (syncBusy) "Синхронизация…" else "↻ Сейчас", fontWeight = FontWeight.SemiBold)
                }
            }

            if (syncProgress.visible) {
                Text(syncProgress.title, fontSize = 12.sp, fontWeight = FontWeight.Medium, color = SheetInk)
                if (syncProgress.detail.isNotBlank()) {
                    Text(syncProgress.detail, fontSize = 11.sp, color = SheetMuted)
                }
                LinearProgressIndicator(
                    progress = { syncProgress.progress / 100f },
                    modifier = Modifier.fillMaxWidth(),
                    color = SheetGold,
                )
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedButton(
                    onClick = onRunProbe,
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text("Проверить", fontSize = 12.sp, color = SheetInk)
                }
                if (syncProfile.activeTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                    OutlinedButton(
                        onClick = {
                            scope.launch {
                                val ok = app.container.syncCoordinator.rediscoverDirectHost()
                                onNoticeTextChange(
                                    if (ok) {
                                        "Адрес компьютера обновлён"
                                    } else {
                                        "Компьютер не найден в домашней сети"
                                    }
                                )
                                onNoticeErrorChange(!ok)
                            }
                        },
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                    ) {
                        Text("Обновить адрес", fontSize = 12.sp, color = SheetInk)
                    }
                }
                OutlinedButton(
                    onClick = { onWizardChange(SyncWizardState.requestChangeTransport(wizard)) },
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text("Сменить способ", fontSize = 12.sp, color = SheetInk)
                }
                TextButton(
                    onClick = {
                        scope.launch {
                            val prof = app.container.syncCoordinator.disconnectActiveTransport()
                            onWizardChange(SyncWizardState.createInitialState(prof, isConnected = false))
                            onNoticeTextChange("Хранилище отключено. Ваши книги на устройстве сохранены.")
                            onNoticeErrorChange(false)
                        }
                    },
                ) {
                    Text("Отключить", color = ErrRed, fontSize = 12.sp)
                }
            }

            if (wizard.changeConfirmOpen) {
                Card(
                    colors = CardDefaults.cardColors(containerColor = Color(0xFFFDF3E7)),
                    border = BorderStroke(1.dp, WarnAmber.copy(alpha = 0.5f)),
                ) {
                    Column(
                        modifier = Modifier.padding(10.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = SyncWizardState.CHANGE_TRANSPORT_WARNING,
                            fontSize = 12.sp,
                            color = WarnAmber,
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(
                                onClick = { onWizardChange(SyncWizardState.confirmChangeTransport(wizard)) },
                                colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                            ) {
                                Text("Выбрать другой способ", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                            }
                            OutlinedButton(
                                onClick = { onWizardChange(SyncWizardState.cancelChangeTransport(wizard)) },
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                            ) {
                                Text("Отмена", fontSize = 12.sp)
                            }
                        }
                    }
                }
            }
        }
    }

    // Contour + Wi-Fi Only Card
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text("Параметры синхронизации", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            PrefSwitchRow("Синхронизировать прогресс, цитаты и словарь", syncProfile.syncMetadata) { checked ->
                onWizardChange(wizard.copy(syncMetadata = checked))
                app.container.syncCoordinator.saveWizardOptions(
                    syncMetadata = checked,
                    syncBookFiles = syncProfile.syncBookFiles,
                    wifiOnlyForBooks = syncProfile.wifiOnlyForBooks,
                )
            }
            PrefSwitchRow("Синхронизировать файлы книг", syncProfile.syncBookFiles) { checked ->
                onWizardChange(wizard.copy(syncBookFiles = checked))
                app.container.syncCoordinator.saveWizardOptions(
                    syncMetadata = syncProfile.syncMetadata,
                    syncBookFiles = checked,
                    wifiOnlyForBooks = syncProfile.wifiOnlyForBooks,
                )
            }
            PrefSwitchRow("Загружать книги только по Wi-Fi", syncProfile.wifiOnlyForBooks) { checked ->
                onWizardChange(wizard.copy(wifiOnlyForBooks = checked))
                app.container.syncCoordinator.saveWizardOptions(
                    syncMetadata = syncProfile.syncMetadata,
                    syncBookFiles = syncProfile.syncBookFiles,
                    wifiOnlyForBooks = checked,
                )
            }
        }
    }

    legacyDriveContent()

    // Auto-sync preferences
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Автосинхронизация", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                TextButton(onClick = { onShowAutoSyncPrefsChange(!showAutoSyncPrefs) }) {
                    Text(if (showAutoSyncPrefs) "Свернуть" else "Открыть", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                }
            }
            if (showAutoSyncPrefs) {
                PrefSwitchRow("Синхронизировать при запуске", prefs.autoSyncOnStartup) { checked ->
                    val updated = prefs.copy(autoSyncOnStartup = checked)
                    onPrefsChange(updated)
                    scope.launch(Dispatchers.IO) { app.container.syncCoordinator.savePreferences(updated) }
                }
                PrefSwitchRow("Проверять позицию при открытии книги", prefs.autoSyncOnBookOpen) { checked ->
                    val updated = prefs.copy(autoSyncOnBookOpen = checked)
                    onPrefsChange(updated)
                    scope.launch(Dispatchers.IO) { app.container.syncCoordinator.savePreferences(updated) }
                }
                PrefSwitchRow("Отправлять позицию при закрытии", prefs.autoSyncOnBookClose) { checked ->
                    val updated = prefs.copy(autoSyncOnBookClose = checked)
                    onPrefsChange(updated)
                    scope.launch(Dispatchers.IO) { app.container.syncCoordinator.savePreferences(updated) }
                }
                PrefSwitchRow("Выгружать новые книги с устройства", prefs.autoUploadLocalBooks) { checked ->
                    val updated = prefs.copy(autoUploadLocalBooks = checked)
                    onPrefsChange(updated)
                    scope.launch(Dispatchers.IO) { app.container.syncCoordinator.savePreferences(updated) }
                }
                Text("Автозагрузка новых книг", fontSize = 13.sp, color = SheetMuted)
                Row(
                    modifier = Modifier.horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    listOf(
                        "all" to "Все",
                        "po_only" to "Только читаемые",
                        "manual" to "Вручную",
                    ).forEach { (mode, label) ->
                        FilterChip(
                            selected = prefs.autoDownloadMode == mode,
                            onClick = {
                                val updated = prefs.copy(autoDownloadMode = mode)
                                onPrefsChange(updated)
                                scope.launch(Dispatchers.IO) { app.container.syncCoordinator.savePreferences(updated) }
                            },
                            label = { Text(label, fontSize = 12.sp) },
                            colors = FilterChipDefaults.filterChipColors(
                                selectedContainerColor = SheetGold,
                                selectedLabelColor = SheetDark,
                            ),
                        )
                    }
                }
            }
        }
    }

    // Events log
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text("Журнал синхронизации (${events.size})", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            if (events.isEmpty()) {
                Text("Событий синхронизации пока нет", color = SheetMuted, fontSize = 12.sp)
            } else {
                val fmt = remember { SimpleDateFormat("dd.MM HH:mm:ss", Locale.getDefault()) }
                events.forEach { ev ->
                    val tint = when (ev.level) {
                        "error" -> ErrRed
                        "warn" -> WarnAmber
                        else -> SheetMuted
                    }
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 2.dp),
                    ) {
                        Text(
                            text = "${fmt.format(Date(ev.createdAt))} • [${ev.kind}] ${ev.bookTitle}".trim(),
                            color = tint,
                            fontSize = 11.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(text = ev.message, color = SheetInk, fontSize = 12.sp)
                    }
                }
            }
        }
    }
}
