package com.myreader.app

import android.app.Application
import android.content.ComponentCallbacks2
import android.content.Intent
import android.net.Uri
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.lookup.RoomWordLookupCacheStore
import com.myreader.app.lookup.WikiLookupClient
import com.myreader.app.lookup.WordLookupCacheStore
import com.myreader.app.opds.OpdsClient
import com.myreader.app.reader.BookSessionManager
import com.myreader.app.sync.DriveCredentialStore
import com.myreader.app.sync.DriveNotConnectedException
import com.myreader.app.sync.GoogleDriveAuthGis
import com.myreader.app.sync.HttpGoogleDriveClient
import com.myreader.app.sync.SyncCoordinator
import com.myreader.app.sync.SyncCredentialStore
import com.myreader.app.sync.SyncEngine
import com.myreader.app.sync.direct.DirectLanTransport
import com.myreader.app.sync.direct.LanDiscovery
import com.myreader.app.sync.transport.GoogleDriveTransport
import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.RemoteStateStore
import com.myreader.app.sync.transport.RetryingTransport
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportCapabilities
import com.myreader.app.sync.transport.TransportQuota
import com.myreader.app.sync.yandex.YandexAuthManager
import com.myreader.app.sync.yandex.YandexDiskTransport
import com.myreader.app.sync.yandex.YandexWebDavCredentialStore
import com.myreader.app.sync.yandex.YandexWebDavTransport
import java.io.InputStream
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

class AppContainer(
    application: Application,
    val appScope: CoroutineScope,
) {
    val storage: AppStorage = AppStorage.fromContext(application).apply {
        ensureDirectories(migrateLegacyCovers = false)
    }
    val database: MyReaderDatabase = MyReaderDatabase.build(application)
    val repository: LibraryRepository = LibraryRepository(database, storage = storage)
    val quotesRepository: QuotesRepository = QuotesRepository(database)
    val languageRepository: LanguageRepository = LanguageRepository(database)
    val sessionManager: BookSessionManager = BookSessionManager(storage)
    val bookImporter: BookImporter = BookImporter(storage, repository, quotesRepository, languageRepository)
    val opdsClient: OpdsClient = OpdsClient(repository, storage, bookImporter)
    val wordLookupCacheStore: WordLookupCacheStore = RoomWordLookupCacheStore(database.wordLookupCacheDao())
    val wikiLookupClient: WikiLookupClient = WikiLookupClient(cacheStore = wordLookupCacheStore)

    val credentialStore: DriveCredentialStore = DriveCredentialStore(storage)
    val syncCredentialStore: SyncCredentialStore = SyncCredentialStore(
        storage = storage,
        legacyDriveStore = credentialStore,
    )
    val syncProfileStore: SyncProfileStore = SyncProfileStore(storage)
    val remoteStateStore: RemoteStateStore = RemoteStateStore(database.remoteStateDao())
    val driveClient: HttpGoogleDriveClient = HttpGoogleDriveClient(
        store = credentialStore,
        storage = storage,
        openBrowser = { url ->
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            application.startActivity(intent)
        },
    )
    val googleDriveAuthGis: GoogleDriveAuthGis = GoogleDriveAuthGis.create(
        context = application,
        credentialStore = syncCredentialStore,
    )
    val publicDriveClient: HttpGoogleDriveClient = HttpGoogleDriveClient(
        store = credentialStore,
        storage = storage,
        openBrowser = {},
        statusProvider = { googleDriveAuthGis.status() },
        tokenProvider = { googleDriveAuthGis.ensureValidToken() },
        forceRefreshProvider = { stale -> googleDriveAuthGis.clearAndReauthorize(stale) },
        onAccountUpdated = { name, email -> googleDriveAuthGis.updateAccountInfo(name, email) },
        onSetFolders = { id, name, path -> googleDriveAuthGis.setFolders(id, name, path) },
    )
    val yandexAuthManager: YandexAuthManager = YandexAuthManager(
        credentialStore = syncCredentialStore,
        clientId = BuildConfig.YANDEX_CLIENT_ID,
        clientSecret = BuildConfig.YANDEX_CLIENT_SECRET,
        openBrowser = { url -> YandexAuthManager.openInCustomTabOrBrowser(application, url) },
    )
    private val gdrivePublicTransport: SyncTransport = RetryingTransport(
        GoogleDriveTransport(
            drive = publicDriveClient,
            rootIdProvider = { googleDriveAuthGis.status().booksFolderId.ifBlank { "root" } },
            providerIdStore = remoteStateStore,
            id = GoogleDriveTransport.PUBLIC_TRANSPORT_ID,
            displayName = "Google Drive",
        )
    )
    private val gdriveTransport: SyncTransport = RetryingTransport(
        GoogleDriveTransport(
            drive = driveClient,
            rootIdProvider = { driveClient.status().booksFolderId.ifBlank { "root" } },
            providerIdStore = remoteStateStore,
        )
    )
    val yandexTransport: SyncTransport = RetryingTransport(
        YandexDiskTransport(tokens = yandexAuthManager)
    )
    val yandexWebDavCredentialStore: YandexWebDavCredentialStore = YandexWebDavCredentialStore(syncCredentialStore)
    val yandexWebDavTransport: SyncTransport = RetryingTransport(
        YandexWebDavTransport(credentialsProvider = { yandexWebDavCredentialStore.load() })
    )
    val lanDiscovery: LanDiscovery = LanDiscovery(application)
    val directLanTransport: DirectLanTransport = DirectLanTransport(
        credentialStore = syncCredentialStore,
        endpointRediscoverer = { targetDeviceId -> lanDiscovery.findHostByDeviceId(targetDeviceId) },
    )
    val directTransport: SyncTransport = RetryingTransport(directLanTransport)
    private val unconfiguredTransport: SyncTransport = object : SyncTransport {
        override val id: String = ""
        override val displayName: String = "Не настроено"
        override val capabilities: TransportCapabilities = TransportCapabilities()
        override suspend fun ping(): TransportQuota = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun ensureDir(relDir: String) = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun list(relDir: String): List<RemoteFile> = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun stat(relPath: String): RemoteFile = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T =
            throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun put(
            relPath: String,
            size: Long,
            options: PutOptions,
            bodyProvider: () -> InputStream,
        ): RemoteFile = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun move(srcPath: String, dstPath: String) = throw DriveNotConnectedException("Хранилище не выбрано")
        override suspend fun delete(relPath: String) = throw DriveNotConnectedException("Хранилище не выбрано")
    }
    private fun activeTransport(): SyncTransport =
        when (syncProfileStore.load()?.activeTransport) {
            SyncProfileStore.TRANSPORT_YANDEX -> yandexTransport
            SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> yandexWebDavTransport
            SyncProfileStore.TRANSPORT_DIRECT -> directTransport
            SyncProfileStore.TRANSPORT_GDRIVE -> gdrivePublicTransport
            SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> gdriveTransport
            else -> unconfiguredTransport
        }
    val syncTransport: SyncTransport = object : SyncTransport {
        override val id: String get() = activeTransport().id
        override val displayName: String get() = activeTransport().displayName
        override val capabilities: TransportCapabilities get() = activeTransport().capabilities
        override suspend fun ping(): TransportQuota = activeTransport().ping()
        override suspend fun ensureDir(relDir: String) = activeTransport().ensureDir(relDir)
        override suspend fun list(relDir: String): List<RemoteFile> = activeTransport().list(relDir)
        override suspend fun stat(relPath: String): RemoteFile = activeTransport().stat(relPath)
        override suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T =
            activeTransport().open(relPath, reader)
        override suspend fun put(
            relPath: String,
            size: Long,
            options: PutOptions,
            bodyProvider: () -> InputStream,
        ): RemoteFile = activeTransport().put(relPath, size, options, bodyProvider)
        override suspend fun move(srcPath: String, dstPath: String) = activeTransport().move(srcPath, dstPath)
        override suspend fun delete(relPath: String) = activeTransport().delete(relPath)
    }
    val syncEngine: SyncEngine = SyncEngine(
        transport = syncTransport,
        repository = repository,
        storage = storage,
        bookImporter = bookImporter,
        sessionManager = sessionManager,
        quotesRepository = quotesRepository,
        languageRepository = languageRepository,
        booksRoot = "",
        isConnected = {
            when (syncProfileStore.load()?.activeTransport) {
                SyncProfileStore.TRANSPORT_YANDEX -> yandexAuthManager.isConnected()
                SyncProfileStore.TRANSPORT_YANDEX_WEBDAV -> yandexWebDavCredentialStore.isConfigured()
                SyncProfileStore.TRANSPORT_DIRECT -> directLanTransport.isConfigured()
                SyncProfileStore.TRANSPORT_GDRIVE -> googleDriveAuthGis.status().connected
                SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> driveClient.status().connected
                else -> false
            }
        },
        hasBooksRoot = {
            when (syncProfileStore.load()?.activeTransport) {
                SyncProfileStore.TRANSPORT_YANDEX,
                SyncProfileStore.TRANSPORT_YANDEX_WEBDAV,
                SyncProfileStore.TRANSPORT_DIRECT -> true
                SyncProfileStore.TRANSPORT_GDRIVE -> googleDriveAuthGis.status().booksFolderId.isNotBlank()
                SyncProfileStore.TRANSPORT_GDRIVE_LEGACY -> driveClient.status().booksFolderId.isNotBlank()
                else -> false
            }
        },
        remoteStateStore = remoteStateStore,
        booksRootProvider = {
            when (syncProfileStore.load()?.activeTransport) {
                SyncProfileStore.TRANSPORT_YANDEX,
                SyncProfileStore.TRANSPORT_YANDEX_WEBDAV,
                SyncProfileStore.TRANSPORT_DIRECT -> "Books"
                else -> ""
            }
        },
    )
    val syncCoordinator: SyncCoordinator = SyncCoordinator(
        context = application,
        driveClient = driveClient,
        syncEngine = syncEngine,
        repository = repository,
        appScope = appScope,
        quotesRepository = quotesRepository,
        languageRepository = languageRepository,
        profileStore = syncProfileStore,
        yandexAuthManager = yandexAuthManager,
        syncTransport = syncTransport,
        directLanTransport = directLanTransport,
        syncCredentialStore = syncCredentialStore,
        lanDiscovery = lanDiscovery,
        googleDriveAuthGis = googleDriveAuthGis,
        publicDriveClient = publicDriveClient,
    )
}

class MyReaderApplication : Application() {
    lateinit var container: AppContainer
        private set

    private val appScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    override fun onCreate() {
        super.onCreate()
        container = AppContainer(this, appScope)
        appScope.launch {
            container.repository.restoreSettingsBackupIfNeeded()
            container.repository.ensureDefaultPresets()
            container.credentialStore.reloadFromDisk()
            container.syncCredentialStore.reloadFromDisk()
            container.googleDriveAuthGis.reloadFromDisk()
            val devId = runCatching { container.repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("")
            container.syncProfileStore.loadOrMigrate(
                legacyDriveConfig = container.credentialStore.getConfig(),
                legacyHasToken = container.syncCredentialStore.hasLegacyDriveToken(),
                defaultDeviceId = devId,
            )
            container.syncCoordinator.refreshStatus()
            container.bookImporter.scanBooksDirectory()
        }
        container.syncCoordinator.onAppStart()
    }

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (!::container.isInitialized) return
        when {
            level >= ComponentCallbacks2.TRIM_MEMORY_BACKGROUND -> {
                container.sessionManager.clearCache()
            }
            level >= ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN -> {
                container.sessionManager.trimMemory(keepBookId = container.sessionManager.activeBookId)
            }
        }
    }

    override fun onLowMemory() {
        super.onLowMemory()
        if (::container.isInitialized) {
            container.sessionManager.clearCache()
        }
    }
}
