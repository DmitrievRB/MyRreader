package com.myreader.app.sync

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.myreader.app.MyReaderApplication
import com.myreader.app.data.model.SyncPreferences
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.sync.direct.DirectConnectionConfig
import com.myreader.app.sync.direct.DirectLanTransport
import com.myreader.app.sync.direct.LanDiscovery
import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.readAllBytes
import com.myreader.app.sync.yandex.YandexAuthManager
import com.myreader.app.sync.yandex.YandexWebDavCredentialStore
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.nio.charset.StandardCharsets
import java.util.concurrent.TimeUnit

class SyncWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {

    override suspend fun doWork(): Result {
        val app = applicationContext as? MyReaderApplication ?: return Result.failure()
        val container = app.container
        if (!container.syncCoordinator.refreshStatus().connected) {
            return Result.success()
        }

        val mode = inputData.getString(SyncWorkScheduler.KEY_SYNC_MODE) ?: SyncWorkScheduler.MODE_FAST
        val wifiOnly = container.syncProfileStore.load()?.wifiOnlyForBooks == true
        val includeHeavy = when (mode) {
            SyncWorkScheduler.MODE_HEAVY -> true
            SyncWorkScheduler.MODE_FAST -> !wifiOnly || container.syncCoordinator.isUnmeteredNetwork()
            else -> !wifiOnly || container.syncCoordinator.isUnmeteredNetwork()
        }

        return runCatching {
            val summary = container.syncEngine.syncAll(trigger = "background_$mode", includeHeavy = includeHeavy)
            container.syncCoordinator.refreshStatus()
            if (mode == SyncWorkScheduler.MODE_FAST && !includeHeavy) {
                SyncWorkScheduler.enqueueHeavySync(applicationContext, wifiOnlyForBooks = true)
            }
            if (summary.queueRemaining > 0 || summary.errors.isNotEmpty()) {
                Result.retry()
            } else {
                Result.success()
            }
        }.getOrElse { err ->
            container.syncCoordinator.refreshStatus()
            when (err) {
                is TransportException.Unauthorized,
                is TransportException.Forbidden,
                is DriveNeedsReconnectException,
                is DriveNotConnectedException,
                is DriveNotConfiguredException -> Result.failure()
                else -> Result.retry()
            }
        }
    }
}

object SyncWorkScheduler {
    private const val UNIQUE_OFFLINE_SYNC = "myreader_offline_sync"
    private const val UNIQUE_HEAVY_SYNC = "myreader_heavy_sync"
    private const val UNIQUE_PERIODIC_SYNC = "myreader_periodic_sync"
    private const val UNIQUE_PERIODIC_HEAVY_SYNC = "myreader_periodic_heavy_sync"

    const val KEY_SYNC_MODE = "sync_mode"
    const val MODE_FAST = "fast"
    const val MODE_HEAVY = "heavy"

    fun enqueuePendingSync(context: Context, wifiOnlyForBooks: Boolean = false) {
        val constraints = Constraints.Builder()
            .setRequiredNetworkType(NetworkType.CONNECTED)
            .build()
        val request = OneTimeWorkRequestBuilder<SyncWorker>()
            .setInputData(workDataOf(KEY_SYNC_MODE to MODE_FAST))
            .setConstraints(constraints)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(
            UNIQUE_OFFLINE_SYNC,
            ExistingWorkPolicy.REPLACE,
            request,
        )
        if (wifiOnlyForBooks) {
            enqueueHeavySync(context, wifiOnlyForBooks = true)
        }
    }

    fun enqueueHeavySync(context: Context, wifiOnlyForBooks: Boolean) {
        val networkType = if (wifiOnlyForBooks) NetworkType.UNMETERED else NetworkType.CONNECTED
        val constraints = Constraints.Builder()
            .setRequiredNetworkType(networkType)
            .build()
        val request = OneTimeWorkRequestBuilder<SyncWorker>()
            .setInputData(workDataOf(KEY_SYNC_MODE to MODE_HEAVY))
            .setConstraints(constraints)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(
            UNIQUE_HEAVY_SYNC,
            ExistingWorkPolicy.REPLACE,
            request,
        )
    }

    fun configurePeriodicSync(context: Context, enabled: Boolean, wifiOnlyForBooks: Boolean = false) {
        val wm = WorkManager.getInstance(context)
        if (!enabled) {
            wm.cancelUniqueWork(UNIQUE_PERIODIC_SYNC)
            wm.cancelUniqueWork(UNIQUE_PERIODIC_HEAVY_SYNC)
            return
        }
        val fastConstraints = Constraints.Builder()
            .setRequiredNetworkType(NetworkType.CONNECTED)
            .build()
        val fastRequest = PeriodicWorkRequestBuilder<SyncWorker>(6, TimeUnit.HOURS)
            .setInputData(workDataOf(KEY_SYNC_MODE to MODE_FAST))
            .setConstraints(fastConstraints)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.MINUTES)
            .build()
        wm.enqueueUniquePeriodicWork(
            UNIQUE_PERIODIC_SYNC,
            ExistingPeriodicWorkPolicy.KEEP,
            fastRequest,
        )
        if (wifiOnlyForBooks) {
            val heavyConstraints = Constraints.Builder()
                .setRequiredNetworkType(NetworkType.UNMETERED)
                .build()
            val heavyRequest = PeriodicWorkRequestBuilder<SyncWorker>(6, TimeUnit.HOURS)
                .setInputData(workDataOf(KEY_SYNC_MODE to MODE_HEAVY))
                .setConstraints(heavyConstraints)
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.MINUTES)
                .build()
            wm.enqueueUniquePeriodicWork(
                UNIQUE_PERIODIC_HEAVY_SYNC,
                ExistingPeriodicWorkPolicy.KEEP,
                heavyRequest,
            )
        } else {
            wm.cancelUniqueWork(UNIQUE_PERIODIC_HEAVY_SYNC)
        }
    }
}

class SyncCoordinator(
    private val context: Context,
    private val driveClient: HttpGoogleDriveClient,
    private val syncEngine: SyncEngine,
    private val repository: LibraryRepository,
    private val appScope: CoroutineScope,
    private val quotesRepository: QuotesRepository? = null,
    private val languageRepository: LanguageRepository? = null,
    private val profileStore: SyncProfileStore? = null,
    private val yandexAuthManager: YandexAuthManager? = null,
    private val syncTransport: SyncTransport? = null,
    private val directLanTransport: DirectLanTransport? = null,
    private val syncCredentialStore: SyncCredentialStore? = null,
    private val lanDiscovery: LanDiscovery? = null,
    private val googleDriveAuthGis: GoogleDriveAuthGis? = null,
    private val publicDriveClient: HttpGoogleDriveClient? = null,
) {
    private val _syncProfile = MutableStateFlow(profileStore?.load() ?: SyncProfile())
    val syncProfile: StateFlow<SyncProfile> = _syncProfile.asStateFlow()

    private val _driveStatus = MutableStateFlow(computeEffectiveStatus())
    val driveStatus: StateFlow<DriveSyncStatus> = _driveStatus.asStateFlow()

    val syncProgress: StateFlow<SyncProgressState> = syncEngine.progress

    private fun computeEffectiveStatus(): DriveSyncStatus {
        val profile = profileStore?.load() ?: return DriveSyncStatus()
        if (profile.activeTransport.isBlank()) return DriveSyncStatus()
        val base = driveClient.status()
        return when (profile.activeTransport) {
            SyncProfileStore.TRANSPORT_YANDEX -> base.copy(
                connected = yandexAuthManager?.isConnected() == true,
                needsReconnect = false,
                lastError = "",
                accountName = "Яндекс Диск",
                accountEmail = "",
                booksFolderId = "Books",
                booksFolderName = "Яндекс Диск",
                booksFolderPath = "Яндекс Диск / Books",
            )
            SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> {
                val creds = syncCredentialStore?.let { YandexWebDavCredentialStore(it).load() }
                base.copy(
                    connected = creds != null,
                    needsReconnect = false,
                    lastError = "",
                    accountName = "Яндекс Диск",
                    accountEmail = if (creds != null) "Пароль приложения • ${creds.login}" else "",
                    booksFolderId = "Books",
                    booksFolderName = "Яндекс Диск",
                    booksFolderPath = "Яндекс Диск / MyReader / Books",
                )
            }
            SyncProfileStore.TRANSPORT_DIRECT -> {
                val cfg = syncCredentialStore?.let { DirectLanTransport.loadConfig(it) }
                val configured = cfg?.isConfigured == true
                base.copy(
                    connected = configured,
                    needsReconnect = false,
                    lastError = "",
                    accountName = cfg?.deviceName?.ifBlank { "Компьютер" } ?: "Прямая связь",
                    accountEmail = if (configured) "${cfg!!.host}:${cfg.port}" else "",
                    booksFolderId = "Books",
                    booksFolderName = cfg?.deviceName?.ifBlank { "Компьютер" } ?: "Компьютер",
                    booksFolderPath = if (configured) "${cfg!!.host}:${cfg.port} / Books" else "",
                )
            }
            SyncProfileStore.TRANSPORT_GDRIVE -> {
                googleDriveAuthGis?.status() ?: base.copy(
                    hasCredentials = false,
                    connected = false,
                    needsReconnect = false,
                    lastError = "",
                )
            }
            SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> base
            "" -> base.copy(
                connected = false,
                needsReconnect = false,
                lastError = "",
            )
            else -> base
        }
    }

    fun refreshStatus(): DriveSyncStatus {
        val profile = profileStore?.load() ?: SyncProfile()
        _syncProfile.value = profile
        val st = computeEffectiveStatus()
        _driveStatus.value = st
        return st
    }

    fun selectTransport(transportId: String): SyncProfile {
        val current = profileStore?.load() ?: SyncProfile()
        val rootPath = when (transportId) {
            SyncProfileStore.TRANSPORT_GDRIVE -> googleDriveAuthGis?.status()?.booksFolderId.orEmpty()
            SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> driveClient.status().booksFolderId
            else -> ""
        }
        val next = current.copy(
            activeTransport = transportId,
            rootPath = rootPath,
        )
        profileStore?.save(next)
        refreshStatus()
        return next
    }

    fun saveWizardOptions(
        syncMetadata: Boolean,
        syncBookFiles: Boolean,
        wifiOnlyForBooks: Boolean,
    ): SyncProfile {
        val current = profileStore?.load() ?: SyncProfile()
        val next = current.copy(
            syncMetadata = syncMetadata,
            syncBookFiles = syncBookFiles,
            wifiOnlyForBooks = wifiOnlyForBooks,
        )
        profileStore?.save(next)
        refreshStatus()
        if (next.activeTransport.isNotBlank() && refreshStatus().connected) {
            SyncWorkScheduler.configurePeriodicSync(context, enabled = true, wifiOnlyForBooks = wifiOnlyForBooks)
        }
        return next
    }

    fun connectYandexWebDav(login: String, appPassword: String): SyncProfile {
        val store = syncCredentialStore
            ?: throw IllegalStateException("Хранилище секретов недоступно")
        YandexWebDavCredentialStore(store).save(login, appPassword)
        return selectTransport(SyncProfileStore.TRANSPORT_YANDEX_WEBDAV)
    }

    suspend fun disconnectActiveTransport(): SyncProfile = withContext(Dispatchers.IO) {
        val current = profileStore?.load() ?: SyncProfile()
        when (current.activeTransport) {
            SyncProfileStore.TRANSPORT_YANDEX -> yandexAuthManager?.disconnect()
            SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> syncCredentialStore?.let { YandexWebDavCredentialStore(it).clear() }
            SyncProfileStore.TRANSPORT_DIRECT -> syncCredentialStore?.deleteSecret(SyncProfileStore.TRANSPORT_DIRECT)
            SyncProfileStore.TRANSPORT_GDRIVE -> googleDriveAuthGis?.disconnect()
            SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> driveClient.disconnect()
        }
        val next = current.copy(
            activeTransport = "",
            rootPath = "",
        )
        profileStore?.save(next)
        SyncWorkScheduler.configurePeriodicSync(context, enabled = false, wifiOnlyForBooks = next.wifiOnlyForBooks)
        refreshStatus()
        next
    }

    suspend fun runProbe(): ProbeOutcome = withContext(Dispatchers.IO) {
        val transport = syncTransport
            ?: return@withContext ProbeOutcome(
                ok = false,
                errorCode = "unauthorized",
                errorMessage = "Хранилище не подключено",
            )
        val profile = profileStore?.load() ?: SyncProfile()
        val activeTid = profile.activeTransport.ifBlank { transport.id }
        val steps = mutableListOf<ProbeStepUi>()

        fun fail(stepName: String, err: Throwable): ProbeOutcome {
            steps.add(ProbeStepUi(name = stepName, ok = false, detail = err.message.orEmpty()))
            val code = SyncWizardState.classifyThrowable(err)
            return ProbeOutcome(
                ok = false,
                transportId = activeTid,
                steps = steps,
                errorCode = code,
                errorMessage = err.message.orEmpty(),
            )
        }

        if (activeTid == SyncProfileStore.TRANSPORT_YANDEX && yandexAuthManager?.isConnected() != true) {
            return@withContext ProbeOutcome(
                ok = false,
                transportId = activeTid,
                errorCode = "unauthorized",
                errorMessage = "Вход в Яндекс Диск не выполнен",
            )
        }
        if (activeTid == SyncProfileStore.TRANSPORT_YANDEX_WEBDAV &&
            syncCredentialStore?.let { YandexWebDavCredentialStore(it).isConfigured() } != true
        ) {
            return@withContext ProbeOutcome(
                ok = false,
                transportId = activeTid,
                errorCode = "unauthorized",
                errorMessage = "Не указаны логин и пароль приложения Яндекс Диска",
            )
        }
        if (activeTid == SyncProfileStore.TRANSPORT_DIRECT && directLanTransport?.isConfigured() != true) {
            return@withContext ProbeOutcome(
                ok = false,
                transportId = activeTid,
                errorCode = "unauthorized",
                errorMessage = "Прямая связь с компьютером не настроена",
            )
        }

        if (activeTid == SyncProfileStore.TRANSPORT_GDRIVE) {
            val auth = googleDriveAuthGis
            val pubClient = publicDriveClient
            if (auth == null || pubClient == null || !auth.status().connected) {
                return@withContext ProbeOutcome(
                    ok = false,
                    transportId = activeTid,
                    errorCode = "unauthorized",
                    errorMessage = "Аккаунт Google Drive не подключён",
                )
            }
            if (auth.status().booksFolderId.isBlank()) {
                val ensureRes = runCatching {
                    GoogleDriveAuthGis.ensureAppRootBooksFolder(pubClient) { id, name, path ->
                        auth.setFolders(id, name, path)
                    }
                }
                ensureRes.exceptionOrNull()?.let { err ->
                    return@withContext fail("ensure_dir", err)
                }
            }
        }
        if (activeTid == SyncProfileStore.TRANSPORT_GDRIVE_LEGACY) {
            val gst = driveClient.status()
            if (!gst.connected) {
                return@withContext ProbeOutcome(
                    ok = false,
                    transportId = activeTid,
                    errorCode = "unauthorized",
                    errorMessage = "Аккаунт Google Drive не подключён",
                )
            }
            if (gst.booksFolderId.isBlank()) {
                val ensureRes = runCatching { ensureDefaultGDriveBooksFolder() }
                ensureRes.exceptionOrNull()?.let { err ->
                    return@withContext fail("ensure_dir", err)
                }
            }
        }

        val booksRoot = when (activeTid) {
            SyncProfileStore.TRANSPORT_YANDEX,
            SyncProfileStore.TRANSPORT_YANDEX_WEBDAV,
            SyncProfileStore.TRANSPORT_DIRECT -> "Books"
            else -> ""
        }

        // 1. Ping
        val quota = try {
            transport.ping()
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            return@withContext fail("ping", err)
        }
        steps.add(ProbeStepUi(name = "ping", ok = true))

        // 2. EnsureDir
        val dirs = buildList {
            if (booksRoot.isNotBlank()) add(booksRoot)
            add(TransportPath.joinPath(booksRoot, ".myreader_positions"))
            add(TransportPath.joinPath(booksRoot, ".myreader_quotes"))
            add(TransportPath.joinPath(booksRoot, ".myreader_layers"))
            add(TransportPath.joinPath(booksRoot, ".myreader_vocab"))
        }
        for (dir in dirs) {
            try {
                transport.ensureDir(dir)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                return@withContext fail("ensure_dir", err)
            }
        }
        steps.add(ProbeStepUi(name = "ensure_dir", ok = true))

        val probePath = TransportPath.joinPath(booksRoot, ".myreader_probe")
        val movedPath = TransportPath.joinPath(booksRoot, ".myreader_probe.moved")
        runCatching { transport.delete(probePath) }
        runCatching { transport.delete(movedPath) }

        val payload = "myreader-sync-probe-v1\n".toByteArray(StandardCharsets.UTF_8)
        try {
            // 3. Put
            try {
                transport.putBytes(probePath, payload)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                return@withContext fail("put", err)
            }
            steps.add(ProbeStepUi(name = "put", ok = true))

            // 4. Open
            try {
                val (readBack, _) = transport.readAllBytes(probePath, maxBytes = 1024L)
                if (!readBack.contentEquals(payload)) {
                    throw IllegalStateException("probe content mismatch")
                }
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                return@withContext fail("open", err)
            }
            steps.add(ProbeStepUi(name = "open", ok = true))

            // 5. Move
            try {
                transport.move(probePath, movedPath)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                return@withContext fail("move", err)
            }
            steps.add(ProbeStepUi(name = "move", ok = true))

            // 6. Delete
            try {
                transport.delete(movedPath)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                return@withContext fail("delete", err)
            }
            steps.add(ProbeStepUi(name = "delete", ok = true))
        } finally {
            runCatching { transport.delete(probePath) }
            runCatching { transport.delete(movedPath) }
        }

        val free = if (quota.known && quota.totalBytes >= quota.usedBytes && quota.usedBytes >= 0L) {
            quota.totalBytes - quota.usedBytes
        } else {
            0L
        }
        refreshStatus()
        ProbeOutcome(
            ok = true,
            transportId = activeTid,
            quotaKnown = quota.known,
            usedBytes = quota.usedBytes,
            totalBytes = quota.totalBytes,
            freeBytes = free,
            steps = steps,
        )
    }

    suspend fun ensurePublicDriveFolderAndRefresh(): DriveSyncStatus = withContext(Dispatchers.IO) {
        val auth = googleDriveAuthGis ?: throw GmsUnavailableException()
        val pubClient = publicDriveClient ?: throw GmsUnavailableException()
        runCatching { pubClient.refreshAccountInfo() }
        val books = GoogleDriveAuthGis.ensureAppRootBooksFolder(pubClient) { id, name, path ->
            auth.setFolders(id, name, path)
        }
        val current = profileStore?.load() ?: SyncProfile()
        if (current.activeTransport.isBlank() || current.activeTransport == SyncProfileStore.TRANSPORT_GDRIVE) {
            profileStore?.save(current.copy(activeTransport = SyncProfileStore.TRANSPORT_GDRIVE, rootPath = books.id))
        }
        refreshStatus()
    }

    /**
     * Explicit user migration from `gdrive_legacy` to public `gdrive` (`drive.file`).
     * Creates `MyReader/Books` in the app's drive.file space without touching the legacy folder or credentials.
     */
    suspend fun migrateGDriveLegacyToPublic(): SyncProfile = withContext(Dispatchers.IO) {
        val auth = googleDriveAuthGis ?: throw GmsUnavailableException()
        val pubClient = publicDriveClient ?: throw GmsUnavailableException()
        if (!auth.status().connected) {
            throw DriveNotConnectedException()
        }
        runCatching { pubClient.refreshAccountInfo() }
        val books = GoogleDriveAuthGis.ensureAppRootBooksFolder(pubClient) { id, name, path ->
            auth.setFolders(id, name, path)
        }
        val current = profileStore?.load() ?: SyncProfile()
        val next = current.copy(
            activeTransport = SyncProfileStore.TRANSPORT_GDRIVE,
            rootPath = books.id,
        )
        profileStore?.save(next)
        refreshStatus()
        next
    }

    private suspend fun ensureDefaultGDriveBooksFolder() {
        val discovered = runCatching { driveClient.discoverFolders() }.getOrNull()
        val best = discovered?.booksCandidates?.firstOrNull()
        if (best != null) {
            driveClient.setFolders(best.id, best.name, best.path)
            return
        }
        val created = driveClient.createFolder("root", "Books")
        driveClient.setFolders(created.id, created.name, "Мой Диск / ${created.name}")
    }

    fun dismissBanner() = syncEngine.dismissProgressBanner()

    fun isNetworkConnected(): Boolean {
        val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return false
        val network = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(network) ?: return false
        return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
    }

    fun isUnmeteredNetwork(): Boolean {
        val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return false
        val network = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(network) ?: return false
        return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
            caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
    }

    private fun wifiOnlyForBooks(): Boolean = profileStore?.load()?.wifiOnlyForBooks == true

    fun onAppStart() {
        appScope.launch(Dispatchers.IO) {
            val st = refreshStatus()
            if (!st.connected) return@launch
            val prefs = repository.getSyncPreferences()
            val wifiOnly = wifiOnlyForBooks()
            SyncWorkScheduler.configurePeriodicSync(context, enabled = true, wifiOnlyForBooks = wifiOnly)
            val pending = repository.getPendingSyncQueue()
            val pendingQuotes = quotesRepository?.getPendingSyncQueue().orEmpty()
            val pendingVocab = languageRepository?.getPendingVocabSyncQueue().orEmpty()
            if ((pending.isNotEmpty() || pendingQuotes.isNotEmpty() || pendingVocab.isNotEmpty()) && !isNetworkConnected()) {
                SyncWorkScheduler.enqueuePendingSync(context, wifiOnlyForBooks = wifiOnly)
                return@launch
            }
            if (prefs.autoSyncOnStartup || pending.isNotEmpty() || pendingQuotes.isNotEmpty() || pendingVocab.isNotEmpty()) {
                if (isNetworkConnected()) {
                    val includeHeavy = !wifiOnly || isUnmeteredNetwork()
                    runCatching { syncEngine.syncAll("startup", includeHeavy = includeHeavy) }
                        .onFailure {
                            if (repository.getPendingSyncQueue().isNotEmpty() ||
                                (quotesRepository?.getPendingSyncQueue()?.isNotEmpty() == true) ||
                                (languageRepository?.getPendingVocabSyncQueue()?.isNotEmpty() == true)
                            ) {
                                SyncWorkScheduler.enqueuePendingSync(context, wifiOnlyForBooks = wifiOnly)
                            }
                        }
                    if (!includeHeavy) {
                        SyncWorkScheduler.enqueueHeavySync(context, wifiOnlyForBooks = true)
                    }
                    refreshStatus()
                } else {
                    SyncWorkScheduler.enqueuePendingSync(context, wifiOnlyForBooks = wifiOnly)
                }
            }
        }
    }

    suspend fun syncOnBookOpenIfEnabled(bookId: Long): Boolean {
        val st = refreshStatus()
        if (!st.connected || !isNetworkConnected()) return false
        val prefs = repository.getSyncPreferences()
        if (!prefs.autoSyncOnBookOpen) return false
        val updated = withTimeoutOrNull(2_800L) {
            runCatching { syncEngine.syncBookOnOpen(bookId) }.getOrNull()
        }
        refreshStatus()
        return updated != null
    }

    fun onBookClosed(bookId: Long) {
        appScope.launch(Dispatchers.IO) {
            val st = refreshStatus()
            if (!st.connected) return@launch
            val prefs = repository.getSyncPreferences()
            if (!prefs.autoSyncOnBookClose) return@launch

            if (!isNetworkConnected()) {
                val book = repository.getBookById(bookId) ?: return@launch
                if (st.booksFolderId.isNotBlank() && book.driveFileId.isBlank() && prefs.autoUploadLocalBooks && book.filePath.isNotBlank()) {
                    repository.enqueueSync("upload_book", book.id, lastError = "ожидание сети")
                }
                if (st.booksFolderId.isNotBlank() && (book.progressPercent > 0.0 || book.chapterIdx > 0 || book.charOffset > 0)) {
                    repository.enqueueSync("push_po", book.id, lastError = "ожидание сети")
                }
                SyncWorkScheduler.enqueuePendingSync(context)
                return@launch
            }

            val pushedOk = runCatching {
                syncEngine.syncBookOnClose(bookId, includeHeavy = !wifiOnlyForBooks() || isUnmeteredNetwork())
            }.getOrDefault(false)
            if (pushedOk && profileStore?.load()?.activeTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                directLanTransport?.notifySyncFinished()
            }
            if (!pushedOk ||
                repository.getPendingSyncQueue().isNotEmpty() ||
                (quotesRepository?.getPendingSyncQueue()?.isNotEmpty() == true) ||
                (languageRepository?.getPendingVocabSyncQueue()?.isNotEmpty() == true)
            ) {
                SyncWorkScheduler.enqueuePendingSync(context, wifiOnlyForBooks = wifiOnlyForBooks())
            }
            refreshStatus()
        }
    }

    fun onQuoteMutation() {
        appScope.launch(Dispatchers.IO) {
            val st = refreshStatus()
            if (!st.connected || st.booksFolderId.isBlank()) return@launch
            if (!isNetworkConnected()) {
                SyncWorkScheduler.enqueuePendingSync(context)
                return@launch
            }
            val res = runCatching { syncEngine.syncQuotesOnly() }.getOrNull()
            if (res != null && res.errors.isEmpty() && profileStore?.load()?.activeTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                directLanTransport?.notifySyncFinished()
            }
            if (res == null || res.errors.isNotEmpty() || (quotesRepository?.getPendingSyncQueue()?.isNotEmpty() == true)) {
                SyncWorkScheduler.enqueuePendingSync(context)
            }
            refreshStatus()
        }
    }

    fun syncQuotesInBackground() {
        appScope.launch(Dispatchers.IO) {
            val st = refreshStatus()
            if (!st.connected || st.booksFolderId.isBlank() || !isNetworkConnected()) return@launch
            runCatching { syncEngine.syncQuotesOnly() }
            refreshStatus()
        }
    }

    fun onVocabMutation() {
        appScope.launch(Dispatchers.IO) {
            val st = refreshStatus()
            if (!st.connected || st.booksFolderId.isBlank()) return@launch
            if (!isNetworkConnected()) {
                SyncWorkScheduler.enqueuePendingSync(context)
                return@launch
            }
            val res = runCatching { syncEngine.syncLanguageOnly() }.getOrNull()
            if (res != null && res.errors.isEmpty() && profileStore?.load()?.activeTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                directLanTransport?.notifySyncFinished()
            }
            if (res == null || res.errors.isNotEmpty() || (languageRepository?.getPendingVocabSyncQueue()?.isNotEmpty() == true)) {
                SyncWorkScheduler.enqueuePendingSync(context)
            }
            refreshStatus()
        }
    }

    suspend fun syncNow(): Result<SyncSummary> {
        val res = runCatching { syncEngine.syncAll("manual") }
        res.onSuccess { sum ->
            val current = profileStore?.load()
            if (current != null && sum.finishedAtMs > 0L) {
                profileStore.save(current.copy(lastSyncAt = sum.finishedAtMs))
            }
            if (current?.activeTransport == SyncProfileStore.TRANSPORT_DIRECT) {
                directLanTransport?.notifySyncFinished()
            }
        }
        res.onFailure {
            if (repository.getPendingSyncQueue().isNotEmpty() ||
                (quotesRepository?.getPendingSyncQueue()?.isNotEmpty() == true) ||
                (languageRepository?.getPendingVocabSyncQueue()?.isNotEmpty() == true)
            ) {
                SyncWorkScheduler.enqueuePendingSync(context)
            }
        }
        refreshStatus()
        return res
    }

    suspend fun rediscoverDirectHost(): Boolean = withContext(Dispatchers.IO) {
        val store = syncCredentialStore ?: return@withContext false
        val discovery = lanDiscovery ?: return@withContext false
        val cfg = DirectLanTransport.loadConfig(store) ?: return@withContext false
        if (cfg.deviceId.isBlank()) return@withContext false
        val found = discovery.findHostByDeviceId(cfg.deviceId) ?: return@withContext false
        DirectLanTransport.saveConfig(store, cfg.copy(host = found.first, port = found.second))
        refreshStatus()
        true
    }

    fun getDirectConfig(): DirectConnectionConfig? =
        syncCredentialStore?.let { DirectLanTransport.loadConfig(it) }

    suspend fun downloadRemoteBook(driveFileId: String): Result<Long> {
        val res = runCatching { syncEngine.downloadRemoteBook(driveFileId) }
        refreshStatus()
        return res
    }

    suspend fun savePreferences(prefs: SyncPreferences) {
        repository.saveSyncPreferences(prefs)
    }
}
