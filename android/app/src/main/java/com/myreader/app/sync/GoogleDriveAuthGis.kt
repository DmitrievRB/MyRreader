package com.myreader.app.sync

import android.accounts.Account
import android.content.Context
import android.content.Intent
import android.content.IntentSender
import com.google.android.gms.auth.api.identity.AuthorizationRequest
import com.google.android.gms.auth.api.identity.ClearTokenRequest
import com.google.android.gms.auth.api.identity.Identity
import com.google.android.gms.auth.api.identity.RevokeAccessRequest
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.android.gms.common.api.Scope
import com.google.android.gms.tasks.Task
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * Thrown when Google Play Services are unavailable on the device (e.g. Huawei/de-Googled ROM),
 * signaling the UI to show a friendly fallback toward Yandex Disk or Direct LAN sync.
 */
class GmsUnavailableException(
    message: String = "На устройстве недоступны сервисы Google Play. Используйте Яндекс Диск или прямую связь по Wi-Fi.",
) : Exception(message)

@Serializable
data class PublicDriveSession(
    val connected: Boolean = false,
    val needsReconnect: Boolean = false,
    val accountEmail: String = "",
    val accountName: String = "",
    val booksFolderId: String = "",
    val booksFolderName: String = "",
    val booksFolderPath: String = "",
    val lastError: String = "",
    val updatedAtMs: Long = 0L,
)

sealed interface GisAuthorizationOutcome {
    data class AccessToken(val token: String) : GisAuthorizationOutcome
    data class ResolutionRequired(val intentSender: IntentSender) : GisAuthorizationOutcome
}

/**
 * Abstraction over GoogleApiAvailability for unit testing without real GMS.
 */
fun interface GmsAvailabilityChecker {
    fun isAvailable(): Boolean
}

/**
 * Abstraction over Google Identity Services AuthorizationClient for unit testing.
 */
interface GoogleDriveGisClient {
    suspend fun authorize(scopes: List<String>, accountEmail: String?): GisAuthorizationOutcome
    fun parseResultFromIntent(data: Intent?): String?
    suspend fun clearToken(token: String)
    suspend fun revokeAccess(scopes: List<String>, accountEmail: String?)
}

private class RealGmsAvailabilityChecker(
    private val context: Context,
) : GmsAvailabilityChecker {
    override fun isAvailable(): Boolean = runCatching {
        GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(context) == ConnectionResult.SUCCESS
    }.getOrDefault(false)
}

private class RealGoogleDriveGisClient(
    private val context: Context,
) : GoogleDriveGisClient {
    override suspend fun authorize(scopes: List<String>, accountEmail: String?): GisAuthorizationOutcome {
        val builder = AuthorizationRequest.builder()
            .setRequestedScopes(scopes.map { Scope(it) })
        val cleanEmail = accountEmail?.trim().orEmpty()
        if (cleanEmail.isNotEmpty()) {
            builder.setAccount(Account(cleanEmail, GOOGLE_ACCOUNT_TYPE))
        }
        val result = Identity.getAuthorizationClient(context)
            .authorize(builder.build())
            .awaitTask()
        return if (result.hasResolution()) {
            val pi = result.pendingIntent
                ?: throw TransportException.Unauthorized("Требуется повторный вход в Google Drive")
            GisAuthorizationOutcome.ResolutionRequired(pi.intentSender)
        } else {
            val token = result.accessToken?.trim().orEmpty()
            if (token.isEmpty()) {
                throw TransportException.Unauthorized("Не удалось получить токен Google Drive")
            }
            GisAuthorizationOutcome.AccessToken(token)
        }
    }

    override fun parseResultFromIntent(data: Intent?): String? {
        if (data == null) return null
        val res = Identity.getAuthorizationClient(context).getAuthorizationResultFromIntent(data)
        return res.accessToken?.trim()?.takeIf { it.isNotEmpty() }
    }

    override suspend fun clearToken(token: String) {
        val clean = token.trim()
        if (clean.isEmpty()) return
        runCatching {
            val req = ClearTokenRequest.builder().setToken(clean).build()
            Identity.getAuthorizationClient(context).clearToken(req).awaitTask()
        }
    }

    override suspend fun revokeAccess(scopes: List<String>, accountEmail: String?) {
        val cleanEmail = accountEmail?.trim().orEmpty()
        if (cleanEmail.isEmpty()) return
        runCatching {
            val req = RevokeAccessRequest.builder()
                .setAccount(Account(cleanEmail, GOOGLE_ACCOUNT_TYPE))
                .setScopes(scopes.map { Scope(it) })
                .build()
            Identity.getAuthorizationClient(context).revokeAccess(req).awaitTask()
        }
    }

    companion object {
        private const val GOOGLE_ACCOUNT_TYPE = "com.google"
    }
}

private suspend fun <T> Task<T>.awaitTask(): T = suspendCancellableCoroutine { cont ->
    addOnSuccessListener { result ->
        if (cont.isActive) cont.resume(result)
    }
    addOnFailureListener { ex ->
        if (cont.isActive) cont.resumeWithException(ex)
    }
    addOnCanceledListener {
        if (cont.isActive) cont.cancel()
    }
}

/**
 * Manages public Google Drive (`drive.file`) authorization via Google Identity Services
 * AuthorizationClient without storing refresh tokens on disk and without touching `gdrive_legacy`.
 *
 * - In interactive UI (`authorizeInteractive()`), returns [GisAuthorizationOutcome.ResolutionRequired]
 *   so Compose can launch the PendingIntent via `ActivityResultContracts.StartIntentSenderForResult`.
 * - In background (`ensureValidToken()` / `SyncWorker`), never shows UI and throws
 *   [TransportException.Unauthorized] when GMS requires resolution or is unavailable.
 */
class GoogleDriveAuthGis(
    private val credentialStore: SyncCredentialStore,
    private val gmsChecker: GmsAvailabilityChecker,
    private val gisClient: GoogleDriveGisClient,
    private val json: Json = Json { ignoreUnknownKeys = true; encodeDefaults = true },
    private val nowMs: () -> Long = System::currentTimeMillis,
) {
    private val lock = Any()
    private val tokenMutex = Mutex()
    private var cachedAccessToken: String = ""
    private var session: PublicDriveSession = PublicDriveSession()

    init {
        reloadFromDisk()
    }

    fun isPlayServicesAvailable(): Boolean = gmsChecker.isAvailable()

    fun reloadFromDisk(): DriveSyncStatus {
        val loaded = runCatching {
            val raw = credentialStore.getSecret(SECRET_KEY) ?: return@runCatching null
            json.decodeFromString(PublicDriveSession.serializer(), raw)
        }.getOrNull() ?: PublicDriveSession()
        synchronized(lock) {
            session = loaded
            return statusLocked()
        }
    }

    private fun persistSessionLocked() {
        val snapshot = session
        runCatching {
            val raw = json.encodeToString(PublicDriveSession.serializer(), snapshot)
            credentialStore.setSecret(SECRET_KEY, raw)
        }
    }

    fun status(): DriveSyncStatus = synchronized(lock) { statusLocked() }

    private fun statusLocked(): DriveSyncStatus {
        val gmsOk = gmsChecker.isAvailable()
        return DriveSyncStatus(
            hasCredentials = gmsOk,
            clientId = "",
            hasClientSecret = false,
            connected = gmsOk && session.connected && !session.needsReconnect,
            needsReconnect = session.needsReconnect,
            lastError = session.lastError,
            accountEmail = session.accountEmail,
            accountName = session.accountName,
            tokenExpiryMs = 0L,
            hasRefreshToken = gmsOk && session.connected,
            booksFolderId = session.booksFolderId,
            booksFolderName = session.booksFolderName,
            booksFolderPath = session.booksFolderPath,
        )
    }

    fun setFolders(booksId: String, booksName: String, booksPath: String): DriveSyncStatus = synchronized(lock) {
        session = session.copy(
            booksFolderId = booksId.trim(),
            booksFolderName = booksName.trim(),
            booksFolderPath = booksPath.trim(),
            updatedAtMs = nowMs(),
        )
        persistSessionLocked()
        statusLocked()
    }

    fun updateAccountInfo(name: String, email: String): DriveSyncStatus = synchronized(lock) {
        session = session.copy(
            accountName = name.trim().ifBlank { session.accountName },
            accountEmail = email.trim().ifBlank { session.accountEmail },
            updatedAtMs = nowMs(),
        )
        persistSessionLocked()
        statusLocked()
    }

    suspend fun authorizeInteractive(): GisAuthorizationOutcome = tokenMutex.withLock {
        if (!gmsChecker.isAvailable()) {
            throw GmsUnavailableException()
        }
        val email = synchronized(lock) { session.accountEmail.ifBlank { null } }
        val outcome = gisClient.authorize(listOf(DRIVE_FILE_SCOPE), email)
        if (outcome is GisAuthorizationOutcome.AccessToken) {
            markAuthorizedLocked(outcome.token)
        }
        outcome
    }

    fun completeFromIntent(data: Intent?): DriveSyncStatus {
        val token = gisClient.parseResultFromIntent(data)?.trim().orEmpty()
        if (token.isEmpty()) {
            throw TransportException.Unauthorized("Вход через Google отменён или не завершён")
        }
        synchronized(lock) {
            markAuthorizedLocked(token)
            return statusLocked()
        }
    }

    private fun markAuthorizedLocked(token: String) {
        cachedAccessToken = token
        session = session.copy(
            connected = true,
            needsReconnect = false,
            lastError = "",
            updatedAtMs = nowMs(),
        )
        persistSessionLocked()
    }

    /**
     * Silent background token acquisition used by `HttpGoogleDriveClient` and `SyncWorker`.
     * Never triggers UI; converts missing GMS or required PendingIntent into Unauthorized.
     */
    suspend fun ensureValidToken(): String = tokenMutex.withLock {
        if (!gmsChecker.isAvailable()) {
            throw TransportException.Unauthorized(GmsUnavailableException().message.orEmpty())
        }
        val (connected, email, cached) = synchronized(lock) {
            Triple(session.connected, session.accountEmail.ifBlank { null }, cachedAccessToken)
        }
        if (!connected) {
            throw DriveNotConnectedException()
        }
        if (cached.isNotEmpty()) {
            return@withLock cached
        }
        try {
            when (val res = gisClient.authorize(listOf(DRIVE_FILE_SCOPE), email)) {
                is GisAuthorizationOutcome.AccessToken -> {
                    synchronized(lock) { markAuthorizedLocked(res.token) }
                    res.token
                }
                is GisAuthorizationOutcome.ResolutionRequired -> {
                    val msg = "Вход устарел, нужно авторизоваться заново"
                    markNeedsReconnect(msg)
                    throw TransportException.Unauthorized(msg)
                }
            }
        } catch (ce: CancellationException) {
            throw ce
        } catch (te: TransportException.Unauthorized) {
            throw te
        } catch (err: Throwable) {
            throw TransportException.Unauthorized(err.message ?: "Не удалось обновить доступ к Google Drive", err)
        }
    }

    /**
     * Clears a stale Play Services cached token after HTTP 401 and requests a fresh token silently once.
     */
    suspend fun clearAndReauthorize(staleToken: String): String = tokenMutex.withLock {
        if (!gmsChecker.isAvailable()) {
            throw TransportException.Unauthorized(GmsUnavailableException().message.orEmpty())
        }
        val toClear = staleToken.trim().ifEmpty { synchronized(lock) { cachedAccessToken } }
        synchronized(lock) {
            if (cachedAccessToken == toClear || toClear.isEmpty()) {
                cachedAccessToken = ""
            }
        }
        if (toClear.isNotEmpty()) {
            gisClient.clearToken(toClear)
        }
        val email = synchronized(lock) { session.accountEmail.ifBlank { null } }
        when (val res = gisClient.authorize(listOf(DRIVE_FILE_SCOPE), email)) {
            is GisAuthorizationOutcome.AccessToken -> {
                synchronized(lock) { markAuthorizedLocked(res.token) }
                res.token
            }
            is GisAuthorizationOutcome.ResolutionRequired -> {
                val msg = "Вход устарел, нужно авторизоваться заново"
                markNeedsReconnect(msg)
                throw TransportException.Unauthorized(msg)
            }
        }
    }

    suspend fun disconnect(): DriveSyncStatus = tokenMutex.withLock {
        val (staleToken, email) = synchronized(lock) {
            val pair = cachedAccessToken to session.accountEmail.ifBlank { null }
            cachedAccessToken = ""
            session = PublicDriveSession()
            pair
        }
        credentialStore.deleteSecret(SECRET_KEY)
        if (gmsChecker.isAvailable()) {
            if (staleToken.isNotEmpty()) {
                runCatching { gisClient.clearToken(staleToken) }
            }
            runCatching { gisClient.revokeAccess(listOf(DRIVE_FILE_SCOPE), email) }
        }
        status()
    }

    private fun markNeedsReconnect(message: String) {
        synchronized(lock) {
            cachedAccessToken = ""
            session = session.copy(
                needsReconnect = true,
                lastError = message,
                updatedAtMs = nowMs(),
            )
            persistSessionLocked()
        }
    }

    companion object {
        const val DRIVE_FILE_SCOPE = "https://www.googleapis.com/auth/drive.file"
        const val SECRET_KEY = SyncProfileStore.TRANSPORT_GDRIVE
        const val APP_ROOT_FOLDER_NAME = "MyReader"
        const val APP_BOOKS_FOLDER_NAME = "Books"

        fun create(context: Context, credentialStore: SyncCredentialStore): GoogleDriveAuthGis =
            GoogleDriveAuthGis(
                credentialStore = credentialStore,
                gmsChecker = RealGmsAvailabilityChecker(context.applicationContext),
                gisClient = RealGoogleDriveGisClient(context.applicationContext),
            )

        /**
         * Idempotently finds or creates `MyReader/Books` at Drive root in `drive.file` mode.
         */
        suspend fun ensureAppRootBooksFolder(
            drive: DriveApi,
            onSetFolders: (id: String, name: String, path: String) -> Unit,
        ): DriveFile {
            val appRoot = ensureChildFolder(drive, "root", APP_ROOT_FOLDER_NAME)
            val books = ensureChildFolder(drive, appRoot.id, APP_BOOKS_FOLDER_NAME)
            val displayPath = "Мой Диск / $APP_ROOT_FOLDER_NAME / $APP_BOOKS_FOLDER_NAME"
            onSetFolders(books.id, books.name, displayPath)
            return books
        }

        private suspend fun ensureChildFolder(
            drive: DriveApi,
            parentId: String,
            name: String,
        ): DriveFile {
            val targetKey = TransportPath.pathKey(name)
            val matches = drive.listChildren(parentId, onlyFolders = true)
                .filter { !it.trashed && it.isFolder && TransportPath.pathKey(it.name) == targetKey }
            if (matches.isNotEmpty()) {
                return matches.sortedWith(
                    compareByDescending<DriveFile> { it.modifiedMs }
                        .thenBy { it.id },
                ).first()
            }
            return drive.createFolder(parentId, name)
        }
    }
}
