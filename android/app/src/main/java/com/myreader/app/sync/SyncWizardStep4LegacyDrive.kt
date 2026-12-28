package com.myreader.app.sync

import androidx.activity.result.IntentSenderRequest
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.sync.transport.SyncProfileStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal fun SyncWizardStep4LegacyDrive(
    app: MyReaderApplication,
    status: DriveSyncStatus,
    migrateConfirmOpen: Boolean,
    migrateBusy: Boolean,
    showGDriveFolders: Boolean,
    discoverBusy: Boolean,
    discovery: DiscoveryResult?,
    browseTarget: String?,
    browseLoading: Boolean,
    listing: FolderListing?,
    newFolderName: String,
    onMigrateConfirmOpenChange: (Boolean) -> Unit,
    onMigrateBusyChange: (Boolean) -> Unit,
    onPendingMigrateAfterAuthChange: (Boolean) -> Unit,
    onShowGDriveFoldersChange: (Boolean) -> Unit,
    onDiscoverBusyChange: (Boolean) -> Unit,
    onDiscoveryChange: (DiscoveryResult?) -> Unit,
    onBrowseTargetChange: (String?) -> Unit,
    onNewFolderNameChange: (String) -> Unit,
    onOpenBrowser: (target: String, folderId: String) -> Unit,
    onLaunchGdriveConsent: (IntentSenderRequest) -> Unit,
    onSelectedTransportChange: (String) -> Unit,
    onNoticeTextChange: (String?) -> Unit,
    onNoticeErrorChange: (Boolean) -> Unit,
    onError: (SyncUiError?) -> Unit,
    onRunProbe: () -> Unit,
    scope: CoroutineScope,
) {
    val gmsAvailable = remember { app.container.googleDriveAuthGis.isPlayServicesAvailable() }
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("Перейти на упрощённый Google Drive", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            Text(
                text = SyncWizardState.GDRIVE_FILE_SCOPE_NOTE,
                color = SheetMuted,
                fontSize = 12.sp,
            )
            if (!gmsAvailable) {
                Text(
                    text = SyncWizardState.GMS_UNAVAILABLE_NOTE,
                    color = WarnAmber,
                    fontSize = 12.sp,
                )
            } else if (migrateConfirmOpen) {
                Text(
                    text = SyncWizardState.GDRIVE_LEGACY_MIGRATION_NOTE,
                    color = WarnAmber,
                    fontSize = 12.sp,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        enabled = !migrateBusy,
                        onClick = {
                            onMigrateBusyChange(true)
                            scope.launch {
                                runCatching {
                                    if (app.container.googleDriveAuthGis.status().connected) {
                                        app.container.syncCoordinator.migrateGDriveLegacyToPublic()
                                        onMigrateConfirmOpenChange(false)
                                        onMigrateBusyChange(false)
                                        onSelectedTransportChange(SyncProfileStore.TRANSPORT_GDRIVE)
                                        onNoticeTextChange("Создана папка MyReader/Books. Старая папка на Google Диске не затронута.")
                                        onNoticeErrorChange(false)
                                        onRunProbe()
                                    } else {
                                        onPendingMigrateAfterAuthChange(true)
                                        when (val outcome = app.container.googleDriveAuthGis.authorizeInteractive()) {
                                            is GisAuthorizationOutcome.AccessToken -> {
                                                onPendingMigrateAfterAuthChange(false)
                                                app.container.syncCoordinator.migrateGDriveLegacyToPublic()
                                                onMigrateConfirmOpenChange(false)
                                                onMigrateBusyChange(false)
                                                onSelectedTransportChange(SyncProfileStore.TRANSPORT_GDRIVE)
                                                onNoticeTextChange("Создана папка MyReader/Books. Старая папка на Google Диске не затронута.")
                                                onNoticeErrorChange(false)
                                                onRunProbe()
                                            }
                                            is GisAuthorizationOutcome.ResolutionRequired -> {
                                                onLaunchGdriveConsent(
                                                    IntentSenderRequest.Builder(outcome.intentSender).build()
                                                )
                                            }
                                        }
                                    }
                                }.onFailure { err ->
                                    onMigrateBusyChange(false)
                                    onPendingMigrateAfterAuthChange(false)
                                    onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_GDRIVE))
                                }
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                    ) {
                        Text(if (migrateBusy) "Переключение…" else "Создать MyReader/Books", fontSize = 12.sp)
                    }
                    OutlinedButton(onClick = { onMigrateConfirmOpenChange(false) }) {
                        Text("Отмена", fontSize = 12.sp, color = SheetInk)
                    }
                }
            } else {
                OutlinedButton(onClick = { onMigrateConfirmOpenChange(true) }) {
                    Text("Перейти на упрощённый режим", fontSize = 12.sp, color = Color(0xFF7A5A2B))
                }
            }
        }
    }

    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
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
                Text("Папка на Google Диске", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                TextButton(onClick = { onShowGDriveFoldersChange(!showGDriveFolders) }) {
                    Text(if (showGDriveFolders) "Свернуть" else "Настроить", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                }
            }
            FolderSelectionRow(
                label = "Папка библиотеки (Книги):",
                value = status.booksFolderPath.ifBlank { status.booksFolderName }.ifBlank { "Не выбрана" },
                onBrowse = {
                    onShowGDriveFoldersChange(true)
                    onOpenBrowser("books", status.booksFolderId.ifBlank { "root" })
                },
            )
            if (showGDriveFolders) {
                OutlinedButton(
                    enabled = !discoverBusy,
                    onClick = {
                        onDiscoverBusyChange(true)
                        scope.launch {
                            runCatching {
                                withContext(Dispatchers.IO) { app.container.driveClient.discoverFolders() }
                            }.onSuccess { res ->
                                onDiscoveryChange(res)
                                app.container.syncCoordinator.refreshStatus()
                            }.onFailure { err ->
                                onNoticeTextChange(err.message ?: "Ошибка поиска папок")
                                onNoticeErrorChange(true)
                            }
                            onDiscoverBusyChange(false)
                        }
                    },
                ) {
                    Text(if (discoverBusy) "Поиск..." else "Автопоиск папок", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                }
                discovery?.booksCandidates?.take(3)?.forEach { c ->
                    CandidateRow(candidate = c) {
                        app.container.driveClient.setFolders(c.id, c.name, c.path)
                        app.container.syncCoordinator.refreshStatus()
                    }
                }
                if (browseTarget != null) {
                    FolderBrowserBox(
                        targetLabel = "Выбор папки книг",
                        loading = browseLoading,
                        listing = listing,
                        newFolderName = newFolderName,
                        onNewFolderNameChange = onNewFolderNameChange,
                        onNavigate = { fid -> onOpenBrowser(browseTarget, fid) },
                        onCreateFolder = {
                            val parentId = listing?.current?.id ?: "root"
                            val name = newFolderName.trim()
                            if (name.isNotEmpty()) {
                                scope.launch {
                                    runCatching {
                                        withContext(Dispatchers.IO) {
                                            app.container.driveClient.createFolder(parentId, name)
                                        }
                                    }.onSuccess {
                                        onNewFolderNameChange("")
                                        onOpenBrowser(browseTarget, parentId)
                                    }.onFailure { err ->
                                        onNoticeTextChange(err.message ?: "Не удалось создать папку")
                                        onNoticeErrorChange(true)
                                    }
                                }
                            }
                        },
                        onSelectCurrent = {
                            val cur = listing ?: return@FolderBrowserBox
                            val path = cur.breadcrumbs.joinToString(" / ") { it.name }.ifBlank { cur.current.name }
                            app.container.driveClient.setFolders(cur.current.id, cur.current.name, path)
                            app.container.syncCoordinator.refreshStatus()
                            onBrowseTargetChange(null)
                        },
                        onClose = { onBrowseTargetChange(null) },
                    )
                }
            }
        }
    }
}

@Composable
internal fun FolderSelectionRow(
    label: String,
    value: String,
    onBrowse: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(label, fontSize = 12.sp, color = SheetMuted)
            Text(value, fontSize = 13.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        TextButton(onClick = onBrowse) {
            Text("Обзор", color = Color(0xFF7A5A2B), fontSize = 12.sp)
        }
    }
}

@Composable
internal fun CandidateRow(
    candidate: FolderCandidate,
    onSelect: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(Color(0xFFF5EFE3))
            .clickable(onClick = onSelect)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(candidate.path, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = SheetInk)
            if (candidate.reason.isNotBlank()) {
                Text(candidate.reason, fontSize = 11.sp, color = SheetMuted)
            }
        }
        Text("Выбрать", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = Color(0xFF7A5A2B))
    }
}

@Composable
internal fun FolderBrowserBox(
    targetLabel: String,
    loading: Boolean,
    listing: FolderListing?,
    newFolderName: String,
    onNewFolderNameChange: (String) -> Unit,
    onNavigate: (String) -> Unit,
    onCreateFolder: () -> Unit,
    onSelectCurrent: () -> Unit,
    onClose: () -> Unit,
) {
    Card(
        colors = CardDefaults.cardColors(containerColor = Color(0xFFF7F2E7)),
        border = BorderStroke(1.dp, SheetGold),
    ) {
        Column(
            modifier = Modifier.padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(targetLabel, fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                TextButton(onClick = onClose, contentPadding = PaddingValues(horizontal = 6.dp, vertical = 2.dp)) {
                    Text("Закрыть", fontSize = 12.sp, color = SheetMuted)
                }
            }

            if (loading) {
                Box(modifier = Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(modifier = Modifier.size(24.dp), color = SheetGold)
                }
            } else if (listing != null) {
                Row(
                    modifier = Modifier.horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    listing.breadcrumbs.forEachIndexed { idx, crumb ->
                        if (idx > 0) Text("/", color = SheetMuted, fontSize = 12.sp)
                        Text(
                            text = crumb.name,
                            color = Color(0xFF7A5A2B),
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.clickable { onNavigate(crumb.id) },
                        )
                    }
                }

                if (listing.folders.isEmpty()) {
                    Text("Подпапок нет", fontSize = 12.sp, color = SheetMuted)
                } else {
                    listing.folders.forEach { folder ->
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(6.dp))
                                .background(Color.White)
                                .clickable { onNavigate(folder.id) }
                                .padding(horizontal = 10.dp, vertical = 8.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text("📁 ${folder.name}", fontSize = 13.sp, color = SheetInk)
                            Text("→", color = SheetMuted)
                        }
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    OutlinedTextField(
                        value = newFolderName,
                        onValueChange = onNewFolderNameChange,
                        modifier = Modifier.weight(1f),
                        singleLine = true,
                        placeholder = { Text("Новая папка...", fontSize = 12.sp) },
                    )
                    OutlinedButton(onClick = onCreateFolder) {
                        Text("+ Папка", fontSize = 12.sp, color = Color(0xFF7A5A2B))
                    }
                }

                Button(
                    onClick = onSelectCurrent,
                    modifier = Modifier.fillMaxWidth(),
                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                ) {
                    Text("Выбрать «${listing.current.name}»", fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}
