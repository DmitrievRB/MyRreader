package com.myreader.app

import android.Manifest
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.lifecycleScope
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.HubScreen
import com.myreader.app.library.LibraryScreen
import com.myreader.app.opds.OpdsCatalogConfig
import com.myreader.app.opds.OpdsScreen
import com.myreader.app.reader.ReaderJumpTarget
import com.myreader.app.reader.ReaderScreen
import com.myreader.app.ui.SyncShowcaseOverlay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

private enum class AppRoute {
    HUB,
    LOCAL_LIBRARY,
    OPDS,
}

class MainActivity : ComponentActivity() {

    private val incomingUriFlow = MutableStateFlow<Uri?>(null)
    private val volumePageEvents = MutableSharedFlow<Int>(extraBufferCapacity = 8)
    private val usingSharedBooksFlow = MutableStateFlow(false)
    private var readerActive = false
    private var volumePagingEnabled = true

    private val legacyStoragePermLauncher = registerForActivityResult(
        ActivityResultContracts.RequestMultiplePermissions(),
    ) {
        refreshSharedStorageAndScan()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        handleIncomingIntent(intent)
        val app = application as MyReaderApplication
        usingSharedBooksFlow.value = app.container.storage.isUsingSharedBooks

        setContent {
            MaterialTheme {
                val scope = rememberCoroutineScope()
                var currentRoute by rememberSaveable { mutableStateOf(AppRoute.HUB) }
                var activeBookId by rememberSaveable { mutableStateOf<Long?>(null) }
                var activeJumpTarget by remember { mutableStateOf<ReaderJumpTarget?>(null) }
                var activeOpdsCatalog by remember { mutableStateOf<OpdsCatalogConfig?>(null) }
                var importError by remember { mutableStateOf<String?>(null) }
                var showcaseDismissed by remember { mutableStateOf(false) }

                val usingSharedBooks by usingSharedBooksFlow.collectAsState()
                val syncProgress by app.container.syncCoordinator.syncProgress.collectAsState()

                LaunchedEffect(syncProgress.visible, syncProgress.phase) {
                    if (!syncProgress.visible) {
                        showcaseDismissed = false
                    }
                }

                val openDocLauncher = rememberLauncherForActivityResult(
                    contract = ActivityResultContracts.OpenDocument(),
                ) { uri: Uri? ->
                    if (uri == null) return@rememberLauncherForActivityResult
                    scope.launch {
                        importError = null
                        runCatching {
                            app.container.bookImporter.importBookFromUri(this@MainActivity, uri)
                        }.onSuccess { bookId ->
                            activeBookId = bookId
                        }.onFailure { err ->
                            importError = err.message ?: "Не удалось импортировать книгу"
                        }
                    }
                }

                LaunchedEffect(Unit) {
                    incomingUriFlow.collect { uri ->
                        if (uri == null) return@collect
                        incomingUriFlow.value = null
                        importError = null
                        runCatching {
                            app.container.bookImporter.importBookFromUri(this@MainActivity, uri)
                        }.onSuccess { bookId ->
                            activeBookId = bookId
                        }.onFailure { err ->
                            importError = err.message ?: "Не удалось открыть файл"
                        }
                    }
                }

                Box(modifier = Modifier.fillMaxSize()) {
                    val currentId = activeBookId
                    readerActive = currentId != null
                    if (currentId != null) {
                        ReaderScreen(
                            bookId = currentId,
                            app = app,
                            volumePageEvents = volumePageEvents,
                            onVolumePagingEnabledChanged = { enabled -> volumePagingEnabled = enabled },
                            initialTarget = activeJumpTarget,
                            onBack = {
                                activeJumpTarget = null
                                activeBookId = null
                            },
                        )
                    } else {
                        when (currentRoute) {
                            AppRoute.HUB -> HubScreen(
                                app = app,
                                usingSharedBooks = usingSharedBooks,
                                onRequestBooksAccess = { requestSharedBooksPermission() },
                                onOpenLocalLibrary = { currentRoute = AppRoute.LOCAL_LIBRARY },
                                onOpenOpdsCatalog = { cat ->
                                    activeOpdsCatalog = cat
                                    currentRoute = AppRoute.OPDS
                                },
                                onPickBookFile = { openDocLauncher.launch(arrayOf("*/*")) },
                                onShowSyncShowcase = { showcaseDismissed = false },
                                importError = importError,
                            )
                            AppRoute.LOCAL_LIBRARY -> LibraryScreen(
                                app = app,
                                onBackToHub = { currentRoute = AppRoute.HUB },
                                onOpenBook = { bookId ->
                                    activeJumpTarget = null
                                    activeBookId = bookId
                                },
                                onOpenBookAt = { bookId, target ->
                                    activeJumpTarget = target
                                    activeBookId = bookId
                                },
                                onPickBookFile = { openDocLauncher.launch(arrayOf("*/*")) },
                                onShowSyncShowcase = { showcaseDismissed = false },
                                importError = importError,
                            )
                            AppRoute.OPDS -> {
                                val cat = activeOpdsCatalog
                                if (cat == null) {
                                    currentRoute = AppRoute.HUB
                                } else {
                                    OpdsScreen(
                                        app = app,
                                        catalog = cat,
                                        onBack = { currentRoute = AppRoute.HUB },
                                        onOpenDownloadedBook = { bookId -> activeBookId = bookId },
                                    )
                                }
                            }
                        }
                    }

                    if (syncProgress.visible && !showcaseDismissed && activeBookId == null) {
                        SyncShowcaseOverlay(
                            syncProgress = syncProgress,
                            onContinueInBackground = {
                                if (syncProgress.phase == "done" || syncProgress.phase == "error") {
                                    app.container.syncCoordinator.dismissBanner()
                                } else {
                                    showcaseDismissed = true
                                }
                            },
                        )
                    }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        refreshSharedStorageAndScan()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIncomingIntent(intent)
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (readerActive && volumePagingEnabled) {
            when (event.keyCode) {
                KeyEvent.KEYCODE_VOLUME_DOWN -> {
                    if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) {
                        lifecycleScope.launch { volumePageEvents.emit(1) }
                    }
                    return true
                }
                KeyEvent.KEYCODE_VOLUME_UP -> {
                    if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) {
                        lifecycleScope.launch { volumePageEvents.emit(-1) }
                    }
                    return true
                }
            }
        }
        return super.dispatchKeyEvent(event)
    }

    private fun refreshSharedStorageAndScan() {
        val app = application as? MyReaderApplication ?: return
        lifecycleScope.launch {
            app.container.storage.switchToSharedBooksIfAvailable(this@MainActivity)
            usingSharedBooksFlow.value = app.container.storage.isUsingSharedBooks
            app.container.repository.restoreSettingsBackupIfNeeded()
            app.container.repository.ensureDefaultPresets()
            app.container.credentialStore.reloadFromDisk()
            app.container.syncCredentialStore.reloadFromDisk()
            app.container.googleDriveAuthGis.reloadFromDisk()
            val devId = runCatching { app.container.repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("")
            app.container.syncProfileStore.loadOrMigrate(
                legacyDriveConfig = app.container.credentialStore.getConfig(),
                legacyHasToken = app.container.syncCredentialStore.hasLegacyDriveToken(),
                defaultDeviceId = devId,
            )
            app.container.syncCoordinator.refreshStatus()
            app.container.bookImporter.scanBooksDirectory()
        }
    }

    private fun requestSharedBooksPermission() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            val intent = Intent(
                Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                Uri.parse("package:$packageName"),
            )
            runCatching { startActivity(intent) }.onFailure {
                startActivity(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION))
            }
        } else {
            legacyStoragePermLauncher.launch(
                arrayOf(
                    Manifest.permission.READ_EXTERNAL_STORAGE,
                    Manifest.permission.WRITE_EXTERNAL_STORAGE,
                )
            )
        }
    }

    private fun handleIncomingIntent(intent: Intent?) {
        if (intent?.action == Intent.ACTION_VIEW) {
            intent.data?.let { uri ->
                incomingUriFlow.value = uri
            }
        }
    }
}
