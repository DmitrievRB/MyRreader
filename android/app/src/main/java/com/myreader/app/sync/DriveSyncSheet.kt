package com.myreader.app.sync

import android.Manifest
import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.myreader.app.MyReaderApplication
import com.myreader.app.data.model.SyncPreferences
import com.myreader.app.sync.direct.ServerTlsProbeResult
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.yandex.YandexDeviceCodeResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.nio.charset.StandardCharsets

internal val SheetBg = Color(0xFFFBF8F1)
internal val SheetInk = Color(0xFF24211E)
internal val SheetMuted = Color(0xFF6B5D4D)
internal val SheetGold = Color(0xFFC9A25B)
internal val SheetDark = Color(0xFF1E1813)
internal val OkGreen = Color(0xFF1A6B3C)
internal val WarnAmber = Color(0xFFB45309)
internal val ErrRed = Color(0xFFB3261E)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DriveSyncSheet(
    app: MyReaderApplication,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val status by app.container.syncCoordinator.driveStatus.collectAsState()
    val syncProfile by app.container.syncCoordinator.syncProfile.collectAsState()
    val syncProgress by app.container.syncCoordinator.syncProgress.collectAsState()
    val events by app.container.repository.observeRecentSyncEvents(20).collectAsState(initial = emptyList())
    val queue by app.container.repository.observePendingSyncQueue().collectAsState(initial = emptyList())

    var wizard by remember {
        mutableStateOf(
            SyncWizardState.createInitialState(
                profile = syncProfile,
                isConnected = status.connected,
            )
        )
    }

    var prefs by remember { mutableStateOf(SyncPreferences()) }
    var clientIdInput by remember(status.clientId) { mutableStateOf(status.clientId) }
    var clientSecretInput by remember { mutableStateOf("") }
    var showCredsEditor by remember { mutableStateOf(false) }
    var showGDriveFolders by remember { mutableStateOf(false) }
    var showAutoSyncPrefs by remember { mutableStateOf(false) }
    var migrateConfirmOpen by remember { mutableStateOf(false) }
    var migrateBusy by remember { mutableStateOf(false) }
    var pendingMigrateAfterAuth by remember { mutableStateOf(false) }

    var yandexDevice by remember { mutableStateOf<YandexDeviceCodeResponse?>(null) }
    var yandexPollJob by remember { mutableStateOf<Job?>(null) }
    var yandexCodeCopied by remember { mutableStateOf(false) }
    val yandexResumeChannel = remember { Channel<Unit>(Channel.CONFLATED) }
    val lifecycleOwner = LocalLifecycleOwner.current
    var yandexCodeInput by remember { mutableStateOf("") }
    var yandexVerifier by remember { mutableStateOf("") }
    var showYandexCodeBlock by remember { mutableStateOf(false) }
    var showYandexAppPassBlock by remember { mutableStateOf(false) }
    var yandexAppLogin by remember { mutableStateOf("") }
    var yandexAppPassword by remember { mutableStateOf("") }

    var showQrScanner by remember { mutableStateOf(false) }
    var showManualDirect by remember { mutableStateOf(false) }
    var directHostInput by remember { mutableStateOf("") }
    var directPortInput by remember { mutableStateOf("48731") }
    var directCodeInput by remember { mutableStateOf("") }
    var directTofuProbe by remember { mutableStateOf<ServerTlsProbeResult?>(null) }
    var directTimeoutHint by remember { mutableStateOf<String?>(null) }

    var authBusy by remember { mutableStateOf(false) }
    var syncBusy by remember { mutableStateOf(false) }
    var discoverBusy by remember { mutableStateOf(false) }
    var discovery by remember { mutableStateOf<DiscoveryResult?>(null) }

    var browseTarget by remember { mutableStateOf<String?>(null) }
    var browseLoading by remember { mutableStateOf(false) }
    var listing by remember { mutableStateOf<FolderListing?>(null) }
    var newFolderName by remember { mutableStateOf("") }

    var noticeText by remember { mutableStateOf<String?>(null) }
    var noticeError by remember { mutableStateOf(false) }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME && authBusy && yandexDevice != null) {
                yandexResumeChannel.trySend(Unit)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    fun copyYandexUserCode(code: String) {
        val trimmed = code.trim()
        if (trimmed.isEmpty()) return
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText("Код входа Яндекс", trimmed))
        yandexCodeCopied = true
        noticeText = "Код $trimmed скопирован — вставьте его в браузере"
        noticeError = false
        Toast.makeText(context, "Код $trimmed скопирован — вставьте его в браузере", Toast.LENGTH_LONG).show()
    }

    LaunchedEffect(Unit) {
        val st = app.container.syncCoordinator.refreshStatus()
        val prof = app.container.syncCoordinator.syncProfile.value
        wizard = SyncWizardState.createInitialState(profile = prof, isConnected = st.connected)
        if (prof.activeTransport == SyncProfileStore.TRANSPORT_YANDEX_WEBDAV) {
            showYandexAppPassBlock = true
        }
        if (
            st.needsReconnect &&
            (prof.activeTransport == SyncProfileStore.TRANSPORT_GDRIVE ||
                prof.activeTransport == SyncProfileStore.TRANSPORT_GDRIVE_LEGACY)
        ) {
            wizard = wizard.copy(error = SyncWizardState.mapSyncError("unauthorized", prof.activeTransport))
        }
        prefs = withContext(Dispatchers.IO) { app.container.repository.getSyncPreferences() }
    }

    fun runProbeStep() {
        wizard = wizard.copy(step = WizardStep.PROBE_AND_OPTIONS, probeBusy = true, error = null)
        noticeText = null
        scope.launch {
            val outcome = runCatching { app.container.syncCoordinator.runProbe() }
                .getOrElse { err ->
                    ProbeOutcome(
                        ok = false,
                        transportId = wizard.selectedTransport,
                        errorCode = SyncWizardState.classifyThrowable(err),
                        errorMessage = err.message.orEmpty(),
                    )
                }
            wizard = SyncWizardState.applyProbeOutcome(wizard, outcome)
        }
    }

    fun resumeYandexPolling(dev: YandexDeviceCodeResponse) {
        authBusy = true
        wizard = wizard.copy(error = null)
        yandexPollJob?.cancel()
        yandexPollJob = scope.launch {
            runCatching {
                app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_YANDEX)
                app.container.yandexAuthManager.pollDeviceToken(
                    deviceCode = dev.deviceCode,
                    intervalMs = (dev.interval.coerceAtLeast(3)) * 1000L,
                    expiresInSec = dev.expiresIn.coerceAtLeast(60),
                    wakeSignal = yandexResumeChannel,
                )
            }.onSuccess {
                yandexDevice = null
                yandexCodeCopied = false
                authBusy = false
                app.container.syncCoordinator.refreshStatus()
                runProbeStep()
            }.onFailure { err ->
                authBusy = false
                if (err !is CancellationException) {
                    wizard = wizard.copy(
                        error = SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_YANDEX)
                    )
                }
            }
        }
    }

    fun openDiskInBrowser(transportId: String) {
        val url = when (transportId) {
            SyncProfileStore.TRANSPORT_YANDEX,
            SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> "https://disk.yandex.ru"
            else -> "https://drive.google.com"
        }
        runCatching {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
        }
    }

    val cameraPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            showQrScanner = true
            noticeText = null
        } else {
            noticeText = "Для сканирования QR-кода нужен доступ к камере. Вы можете ввести адрес и код вручную."
            noticeError = true
            showManualDirect = true
        }
    }

    val gdriveConsentLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartIntentSenderForResult(),
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK && result.data != null) {
            scope.launch {
                runCatching {
                    app.container.googleDriveAuthGis.completeFromIntent(result.data)
                    if (pendingMigrateAfterAuth) {
                        pendingMigrateAfterAuth = false
                        app.container.syncCoordinator.migrateGDriveLegacyToPublic()
                        migrateConfirmOpen = false
                        migrateBusy = false
                        wizard = wizard.copy(selectedTransport = SyncProfileStore.TRANSPORT_GDRIVE)
                        noticeText = "Создана папка MyReader/Books. Старая папка на Google Диске не затронута."
                        noticeError = false
                    } else {
                        app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_GDRIVE)
                        app.container.syncCoordinator.ensurePublicDriveFolderAndRefresh()
                    }
                }.onSuccess {
                    authBusy = false
                    runProbeStep()
                }.onFailure { err ->
                    authBusy = false
                    migrateBusy = false
                    pendingMigrateAfterAuth = false
                    wizard = wizard.copy(error = SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_GDRIVE))
                }
            }
        } else {
            authBusy = false
            migrateBusy = false
            pendingMigrateAfterAuth = false
            noticeText = "Вход через Google отменён"
            noticeError = false
        }
    }

    val jsonPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                withContext(Dispatchers.IO) {
                    val raw = context.contentResolver.openInputStream(uri)?.use {
                        it.readBytes().toString(StandardCharsets.UTF_8)
                    } ?: error("Не удалось прочитать файл")
                    app.container.driveClient.importCredentialsJson(raw)
                }
            }.onSuccess {
                app.container.syncCoordinator.refreshStatus()
                showCredsEditor = false
                noticeText = "Файл ключа загружен. Нажмите «Войти через Google»."
                noticeError = false
            }.onFailure { err ->
                noticeText = err.message ?: "Ошибка импорта файла"
                noticeError = true
            }
        }
    }

    fun openBrowser(target: String, folderId: String = "root") {
        browseTarget = target
        browseLoading = true
        noticeText = null
        scope.launch {
            runCatching {
                withContext(Dispatchers.IO) { app.container.driveClient.browseFolder(folderId) }
            }.onSuccess { res ->
                listing = res
                browseLoading = false
            }.onFailure { err ->
                browseLoading = false
                noticeText = err.message ?: "Не удалось загрузить список папок"
                noticeError = true
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = {
            yandexPollJob?.cancel()
            onDismiss()
        },
        sheetState = sheetState,
        containerColor = SheetBg,
        contentColor = SheetInk,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 660.dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column {
                    Text(
                        text = "Центральное хранилище",
                        color = SheetInk,
                        fontSize = 20.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Serif,
                    )
                    Spacer(modifier = Modifier.height(4.dp))
                    WizardStepperRow(currentStep = wizard.step)
                }
                TextButton(
                    onClick = {
                        yandexPollJob?.cancel()
                        onDismiss()
                    },
                ) {
                    Text("Закрыть", color = SheetMuted)
                }
            }

            wizard.error?.let { uiErr ->
                Card(
                    colors = CardDefaults.cardColors(containerColor = Color(0xFFFDF3E7)),
                    border = BorderStroke(1.dp, WarnAmber.copy(alpha = 0.5f)),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(12.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = uiErr.message,
                            color = WarnAmber,
                            fontSize = 13.sp,
                            modifier = Modifier.weight(1f).padding(end = 8.dp),
                        )
                        Button(
                            onClick = {
                                when (uiErr.action) {
                                    SyncErrorAction.REAUTH -> {
                                        wizard = wizard.copy(step = WizardStep.CONNECT, error = null)
                                    }
                                    SyncErrorAction.OPEN_DISK -> openDiskInBrowser(wizard.selectedTransport)
                                    SyncErrorAction.RETRY -> {
                                        if (
                                            wizard.step == WizardStep.CONNECT &&
                                            wizard.selectedTransport == SyncProfileStore.TRANSPORT_YANDEX &&
                                            yandexDevice != null
                                        ) {
                                            resumeYandexPolling(yandexDevice!!)
                                        } else if (wizard.step == WizardStep.PROBE_AND_OPTIONS) {
                                            runProbeStep()
                                        } else {
                                            syncBusy = true
                                            wizard = wizard.copy(error = null)
                                            scope.launch {
                                                app.container.syncCoordinator.syncNow()
                                                    .onFailure { err ->
                                                        wizard = wizard.copy(
                                                            error = SyncWizardState.mapThrowable(err, syncProfile.activeTransport)
                                                        )
                                                    }
                                                syncBusy = false
                                            }
                                        }
                                    }
                                    SyncErrorAction.CHECK_WIFI -> {
                                        scope.launch {
                                            val found = app.container.syncCoordinator.rediscoverDirectHost()
                                            if (found) {
                                                wizard = wizard.copy(error = null)
                                                noticeText = "Адрес компьютера обновлён в домашней сети"
                                                noticeError = false
                                                if (wizard.step == WizardStep.PROBE_AND_OPTIONS) {
                                                    runProbeStep()
                                                }
                                            } else {
                                                noticeText = "Компьютер не найден. Проверьте Wi-Fi, Брандмауэр Windows и, при смене сети, сопрягите заново."
                                                noticeError = true
                                            }
                                        }
                                    }
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text(uiErr.actionLabel, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
            }

            noticeText?.let { msg ->
                Card(
                    colors = CardDefaults.cardColors(
                        containerColor = if (noticeError) Color(0xFFFDECEC) else Color(0xFFEAF6EF),
                    ),
                    border = BorderStroke(1.dp, if (noticeError) ErrRed.copy(alpha = 0.4f) else OkGreen.copy(alpha = 0.4f)),
                ) {
                    Text(
                        text = msg,
                        color = if (noticeError) ErrRed else OkGreen,
                        fontSize = 13.sp,
                        modifier = Modifier.padding(10.dp),
                    )
                }
            }

            when (wizard.step) {
                WizardStep.CHOOSE_TRANSPORT -> {
                    SyncWizardStep1Choose(
                        onSelectTransport = { transportId ->
                            if (transportId != SyncProfileStore.TRANSPORT_DIRECT) {
                                app.container.syncCoordinator.selectTransport(transportId)
                            }
                            wizard = SyncWizardState.selectTransport(wizard, transportId)
                            noticeText = null
                            directTimeoutHint = null
                            directTofuProbe = null
                            showQrScanner = false
                        },
                    )
                }

                WizardStep.CONNECT -> {
                    TextButton(
                        onClick = {
                            yandexPollJob?.cancel()
                            authBusy = false
                            wizard = wizard.copy(step = WizardStep.CHOOSE_TRANSPORT, error = null)
                        },
                        contentPadding = PaddingValues(horizontal = 4.dp, vertical = 0.dp),
                    ) {
                        Text("← Назад к выбору способа", color = Color(0xFF7A5A2B), fontSize = 13.sp)
                    }

                    if (wizard.selectedTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                        SyncWizardStep2Direct(
                            app = app,
                            syncProfile = syncProfile,
                            authBusy = authBusy,
                            showQrScanner = showQrScanner,
                            showManualDirect = showManualDirect,
                            directHostInput = directHostInput,
                            directPortInput = directPortInput,
                            directCodeInput = directCodeInput,
                            directTofuProbe = directTofuProbe,
                            directTimeoutHint = directTimeoutHint,
                            onAuthBusyChange = { authBusy = it },
                            onShowQrScannerChange = { showQrScanner = it },
                            onShowManualDirectChange = { showManualDirect = it },
                            onDirectHostChange = { directHostInput = it },
                            onDirectPortChange = { directPortInput = it },
                            onDirectCodeChange = { directCodeInput = it },
                            onDirectTofuProbeChange = { directTofuProbe = it },
                            onDirectTimeoutHintChange = { directTimeoutHint = it },
                            onRequestCameraPermission = { cameraPermissionLauncher.launch(Manifest.permission.CAMERA) },
                            onError = { wizard = wizard.copy(error = it) },
                            onProbeStep = ::runProbeStep,
                            scope = scope,
                        )
                    } else if (wizard.selectedTransport == SyncProfileStore.TRANSPORT_YANDEX ||
                        wizard.selectedTransport == SyncProfileStore.TRANSPORT_YANDEX_WEBDAV
                    ) {
                        SyncWizardStep2Yandex(
                            app = app,
                            syncProfile = syncProfile,
                            selectedTransport = wizard.selectedTransport,
                            authBusy = authBusy,
                            yandexDevice = yandexDevice,
                            yandexCodeCopied = yandexCodeCopied,
                            yandexResumeChannel = yandexResumeChannel,
                            yandexCodeInput = yandexCodeInput,
                            yandexVerifier = yandexVerifier,
                            showYandexCodeBlock = showYandexCodeBlock,
                            showYandexAppPassBlock = showYandexAppPassBlock,
                            yandexAppLogin = yandexAppLogin,
                            yandexAppPassword = yandexAppPassword,
                            onAuthBusyChange = { authBusy = it },
                            onYandexDeviceChange = { yandexDevice = it },
                            onYandexCodeCopiedChange = { yandexCodeCopied = it },
                            onCancelYandexPoll = { yandexPollJob?.cancel() },
                            onReplaceYandexPollJob = { yandexPollJob = it },
                            onYandexCodeInputChange = { yandexCodeInput = it },
                            onYandexVerifierChange = { yandexVerifier = it },
                            onShowYandexCodeBlockChange = { showYandexCodeBlock = it },
                            onShowYandexAppPassBlockChange = { showYandexAppPassBlock = it },
                            onYandexAppLoginChange = { yandexAppLogin = it },
                            onYandexAppPasswordChange = { yandexAppPassword = it },
                            onSelectedTransportChange = { wizard = wizard.copy(selectedTransport = it) },
                            onCopyYandexUserCode = ::copyYandexUserCode,
                            onNoticeTextChange = { noticeText = it },
                            onNoticeErrorChange = { noticeError = it },
                            onError = { wizard = wizard.copy(error = it) },
                            onProbeStep = ::runProbeStep,
                            scope = scope,
                        )
                    } else {
                        SyncWizardStep2Google(
                            app = app,
                            selectedTransport = wizard.selectedTransport,
                            status = status,
                            authBusy = authBusy,
                            clientIdInput = clientIdInput,
                            clientSecretInput = clientSecretInput,
                            showCredsEditor = showCredsEditor,
                            onAuthBusyChange = { authBusy = it },
                            onPendingMigrateAfterAuthChange = { pendingMigrateAfterAuth = it },
                            onClientIdChange = { clientIdInput = it },
                            onClientSecretChange = { clientSecretInput = it },
                            onShowCredsEditorChange = { showCredsEditor = it },
                            onLaunchGdriveConsent = { gdriveConsentLauncher.launch(it) },
                            onPickCredentialsJson = { jsonPicker.launch(arrayOf("application/json", "*/*")) },
                            onSelectTransport = { wizard = SyncWizardState.selectTransport(wizard, it) },
                            onNoticeTextChange = { noticeText = it },
                            onNoticeErrorChange = { noticeError = it },
                            onError = { wizard = wizard.copy(error = it) },
                            onProbeStep = ::runProbeStep,
                            scope = scope,
                        )
                    }
                }

                WizardStep.PROBE_AND_OPTIONS -> {
                    SyncWizardStep3Probe(
                        wizard = wizard,
                        onBack = { wizard = wizard.copy(step = WizardStep.CONNECT, error = null) },
                        onRunProbe = ::runProbeStep,
                        onSyncMetadataChange = { wizard = wizard.copy(syncMetadata = it) },
                        onSyncBookFilesChange = { wizard = wizard.copy(syncBookFiles = it) },
                        onWifiOnlyChange = { wizard = wizard.copy(wifiOnlyForBooks = it) },
                        onDone = {
                            app.container.syncCoordinator.saveWizardOptions(
                                syncMetadata = wizard.syncMetadata,
                                syncBookFiles = wizard.syncBookFiles,
                                wifiOnlyForBooks = wizard.wifiOnlyForBooks,
                            )
                            wizard = wizard.copy(step = WizardStep.MANAGE, error = null)
                        },
                    )
                }

                WizardStep.MANAGE -> {
                    SyncWizardStep4Manage(
                        app = app,
                        wizard = wizard,
                        status = status,
                        syncProfile = syncProfile,
                        syncProgress = syncProgress,
                        prefs = prefs,
                        events = events,
                        queue = queue,
                        syncBusy = syncBusy,
                        showAutoSyncPrefs = showAutoSyncPrefs,
                        onWizardChange = { wizard = it },
                        onPrefsChange = { prefs = it },
                        onSyncBusyChange = { syncBusy = it },
                        onShowAutoSyncPrefsChange = { showAutoSyncPrefs = it },
                        onNoticeTextChange = { noticeText = it },
                        onNoticeErrorChange = { noticeError = it },
                        onRunProbe = ::runProbeStep,
                        scope = scope,
                        legacyDriveContent = {
                            if (syncProfile.activeTransport == SyncProfileStore.TRANSPORT_GDRIVE_LEGACY) {
                                SyncWizardStep4LegacyDrive(
                                    app = app,
                                    status = status,
                                    migrateConfirmOpen = migrateConfirmOpen,
                                    migrateBusy = migrateBusy,
                                    showGDriveFolders = showGDriveFolders,
                                    discoverBusy = discoverBusy,
                                    discovery = discovery,
                                    browseTarget = browseTarget,
                                    browseLoading = browseLoading,
                                    listing = listing,
                                    newFolderName = newFolderName,
                                    onMigrateConfirmOpenChange = { migrateConfirmOpen = it },
                                    onMigrateBusyChange = { migrateBusy = it },
                                    onPendingMigrateAfterAuthChange = { pendingMigrateAfterAuth = it },
                                    onShowGDriveFoldersChange = { showGDriveFolders = it },
                                    onDiscoverBusyChange = { discoverBusy = it },
                                    onDiscoveryChange = { discovery = it },
                                    onBrowseTargetChange = { browseTarget = it },
                                    onNewFolderNameChange = { newFolderName = it },
                                    onOpenBrowser = ::openBrowser,
                                    onLaunchGdriveConsent = { gdriveConsentLauncher.launch(it) },
                                    onSelectedTransportChange = { wizard = wizard.copy(selectedTransport = it) },
                                    onNoticeTextChange = { noticeText = it },
                                    onNoticeErrorChange = { noticeError = it },
                                    onError = { wizard = wizard.copy(error = it) },
                                    onRunProbe = ::runProbeStep,
                                    scope = scope,
                                )
                            }
                        },
                    )
                }
            }
        }
    }
}
