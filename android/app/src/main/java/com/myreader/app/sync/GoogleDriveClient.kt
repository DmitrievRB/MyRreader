package com.myreader.app.sync

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.transport.TransportQuota
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.io.BufferedReader
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.ServerSocket
import java.net.SocketTimeoutException
import java.net.URI
import java.net.URL
import java.net.URLDecoder
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.security.SecureRandom
import java.time.Instant
import java.util.Base64
import java.util.Locale
import java.util.concurrent.atomic.AtomicReference

interface DriveApi {
    fun status(): DriveSyncStatus
    suspend fun ensureValidToken(): String
    suspend fun listChildren(folderId: String, onlyFolders: Boolean = false): List<DriveFile>
    suspend fun getFile(fileId: String): DriveFile
    suspend fun browseFolder(folderId: String): FolderListing
    suspend fun createFolder(parentId: String, name: String): DriveFile
    suspend fun discoverFolders(): DiscoveryResult
    suspend fun downloadBytes(fileId: String, maxBytes: Long = 2L * 1024L * 1024L): ByteArray
    suspend fun downloadFileToPath(fileId: String, destFile: File)
    suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray): DriveFile
    suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String): DriveFile
    suspend fun updateFileContent(fileId: String, newName: String? = null, mimeType: String, bytes: ByteArray): DriveFile
    suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String? = null): DriveFile
    suspend fun deleteFile(fileId: String)
    suspend fun getStorageQuota(): TransportQuota = TransportQuota(known = false)

    suspend fun <T> openFileStream(fileId: String, reader: suspend (InputStream) -> T): T {
        val bytes = downloadBytes(fileId, maxBytes = 64L * 1024L * 1024L)
        return bytes.inputStream().use { reader(it) }
    }

    suspend fun uploadStream(
        parentId: String,
        name: String,
        mimeType: String,
        size: Long,
        streamProvider: () -> InputStream,
    ): DriveFile {
        val bytes = streamProvider().use { it.readBytes() }
        return uploadNewFile(parentId, name, mimeType, bytes)
    }

    suspend fun updateFileStream(
        fileId: String,
        newName: String? = null,
        mimeType: String,
        size: Long,
        streamProvider: () -> InputStream,
    ): DriveFile {
        val bytes = streamProvider().use { it.readBytes() }
        return updateFileContent(fileId, newName, mimeType, bytes)
    }
}

data class DriveEndpointOptions(
    val authUrl: String = "https://accounts.google.com/o/oauth2/v2/auth",
    val tokenUrl: String = "https://oauth2.googleapis.com/token",
    val revokeUrl: String = "https://oauth2.googleapis.com/revoke",
    val apiBaseUrl: String = "https://www.googleapis.com/drive/v3",
    val uploadBaseUrl: String = "https://www.googleapis.com/upload/drive/v3",
    val authTimeoutMs: Long = 180_000L,
    val nowMs: () -> Long = System::currentTimeMillis,
)

class HttpGoogleDriveClient(
    private val store: DriveCredentialStore,
    private val storage: AppStorage,
    private val openBrowser: (String) -> Unit,
    private val options: DriveEndpointOptions = DriveEndpointOptions(),
    private val statusProvider: (() -> DriveSyncStatus)? = null,
    private val tokenProvider: (suspend () -> String)? = null,
    private val forceRefreshProvider: (suspend (String) -> String)? = null,
    private val onAccountUpdated: ((name: String, email: String) -> Unit)? = null,
    private val onSetFolders: ((booksId: String, booksName: String, booksPath: String) -> DriveSyncStatus)? = null,
) : DriveApi {

    private val json = Json { ignoreUnknownKeys = true }
    private val refreshMutex = Mutex()
    private val authMutex = Mutex()
    private val activeServerSocket = AtomicReference<ServerSocket?>(null)
    private val secureRandom = SecureRandom()

    override fun status(): DriveSyncStatus = statusProvider?.invoke() ?: store.status()

    fun saveCredentials(clientId: String, clientSecret: String): DriveSyncStatus =
        store.saveCredentials(clientId, clientSecret)

    fun importCredentialsJson(rawJson: String): DriveSyncStatus =
        store.importCredentialsJson(rawJson)

    fun setFolders(
        booksId: String,
        booksName: String,
        booksPath: String,
    ): DriveSyncStatus = onSetFolders?.invoke(booksId, booksName, booksPath) ?: store.setFolders(booksId, booksName, booksPath)

    fun cancelAuth() {
        runCatching { activeServerSocket.getAndSet(null)?.close() }
    }

    suspend fun connect(forceAccountSelect: Boolean = false): DriveSyncStatus = authMutex.withLock {
        val cfg = store.getConfig()
        val clientId = cfg.clientId.trim()
        val clientSecret = cfg.clientSecret.trim()
        if (clientId.isEmpty()) throw DriveNotConfiguredException()

        val stateStr = randomBase64Url(24)
        val codeVerifier = randomBase64Url(48)
        val codeChallenge = pkceChallengeS256(codeVerifier)

        val serverSocket = withContext(Dispatchers.IO) {
            ServerSocket(0, 4, InetAddress.getByName("127.0.0.1")).apply {
                soTimeout = options.authTimeoutMs.toInt().coerceAtLeast(5_000)
            }
        }
        activeServerSocket.set(serverSocket)

        val redirectUri = "http://127.0.0.1:${serverSocket.localPort}/callback"
        val authUrl = buildAuthUrl(clientId, redirectUri, stateStr, codeChallenge, forceAccountSelect)

        val authCode = try {
            withContext(Dispatchers.Main) {
                openBrowser(authUrl)
            }
            withTimeout(options.authTimeoutMs) {
                withContext(Dispatchers.IO) {
                    awaitLoopbackCode(serverSocket, stateStr)
                }
            }
        } catch (ce: CancellationException) {
            throw DriveAuthCancelledException()
        } catch (ste: SocketTimeoutException) {
            throw IOException("Истекло время ожидания авторизации в браузере", ste)
        } finally {
            activeServerSocket.compareAndSet(serverSocket, null)
            runCatching { serverSocket.close() }
        }

        val tok = exchangeCode(clientId, clientSecret, authCode, redirectUri, codeVerifier)
        store.saveToken(tok)
        runCatching { refreshAccountInfo() }
        store.status()
    }

    suspend fun verifyConnection(): DriveSyncStatus {
        refreshAccountInfo()
        return store.status()
    }

    suspend fun disconnect(): DriveSyncStatus {
        val tok = store.getToken()
        val revokeToken = tok?.refreshToken?.takeIf { it.isNotBlank() } ?: tok?.accessToken.orEmpty()
        val statusAfterClear = store.clearSession()
        if (revokeToken.isNotBlank() && options.revokeUrl.isNotBlank()) {
            withContext(Dispatchers.IO) {
                runCatching {
                    val conn = openConnection(options.revokeUrl, "POST")
                    conn.connectTimeout = 5_000
                    conn.readTimeout = 5_000
                    conn.setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
                    conn.doOutput = true
                    conn.outputStream.use { os ->
                        os.write("token=${urlEncode(revokeToken)}".toByteArray(StandardCharsets.UTF_8))
                    }
                    conn.responseCode
                    conn.disconnect()
                }
            }
        }
        return statusAfterClear
    }

    suspend fun refreshAccountInfo(): Pair<String, String> {
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/about?fields=user(displayName,emailAddress)"
        val body = doAuthorizedJsonGet(endpoint)
        val payload = json.decodeFromString(AboutResponseWire.serializer(), body)
        val name = payload.user?.displayName?.trim().orEmpty()
        val email = payload.user?.emailAddress?.trim().orEmpty()
        if (onAccountUpdated != null) {
            onAccountUpdated.invoke(name, email)
        } else {
            store.updateAccountInfo(name, email)
        }
        return name to email
    }

    override suspend fun ensureValidToken(): String {
        if (tokenProvider != null) {
            return tokenProvider.invoke()
        }
        val cfg = store.getConfig()
        val tok = store.getToken() ?: throw DriveNotConnectedException()
        if (cfg.needsReconnect) throw DriveNeedsReconnectException(cfg.lastError.ifBlank { "Требуется переподключение к Google Drive" })
        if (!tok.needsRefresh(options.nowMs())) {
            return tok.accessToken
        }
        return refreshToken("")
    }

    private suspend fun forceRefreshToken(failedAccessToken: String): String {
        if (forceRefreshProvider != null) {
            return forceRefreshProvider.invoke(failedAccessToken)
        }
        return refreshToken(failedAccessToken)
    }

    private suspend fun refreshToken(failedAccessToken: String): String = refreshMutex.withLock {
        val cfg = store.getConfig()
        val tok = store.getToken() ?: throw DriveNotConnectedException()
        val now = options.nowMs()
        if (failedAccessToken.isNotEmpty() && tok.accessToken.isNotEmpty() && tok.accessToken != failedAccessToken && !tok.needsRefresh(now)) {
            return@withLock tok.accessToken
        }
        if (failedAccessToken.isEmpty() && !tok.needsRefresh(now) && !cfg.needsReconnect) {
            return@withLock tok.accessToken
        }
        if (cfg.clientId.isBlank()) throw DriveNotConfiguredException()
        if (tok.refreshToken.isBlank()) {
            store.markNeedsReconnect("Отсутствует refresh_token. Нажмите «Переподключить».")
            throw DriveNeedsReconnectException()
        }

        val params = linkedMapOf(
            "client_id" to cfg.clientId.trim(),
            "refresh_token" to tok.refreshToken,
            "grant_type" to "refresh_token",
        )
        if (cfg.clientSecret.isNotBlank()) {
            params["client_secret"] = cfg.clientSecret.trim()
        }

        val result = postTokenForm(params)
        if (result.errorCode != null) {
            if (isPermanentOAuthError(result.errorCode)) {
                val msg = "Токен Google Drive истёк или отозван (${result.errorCode}). Нажмите «Переподключить». Чтобы токен не сгорал каждые 7 дней, переведите приложение в статус In Production."
                store.markNeedsReconnect(msg)
                throw DriveNeedsReconnectException(msg)
            }
            throw result.exception ?: DriveApiException(result.statusCode, result.errorCode, "Ошибка обновления токена")
        }
        val newToken = result.token!!.copy(
            refreshToken = result.token.refreshToken.ifBlank { tok.refreshToken },
            obtainedAtMs = if (tok.obtainedAtMs > 0L) tok.obtainedAtMs else result.token.obtainedAtMs,
            lastRefreshMs = now,
        )
        store.saveToken(newToken)
        newToken.accessToken
    }

    override suspend fun getFile(fileId: String): DriveFile {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        val raw = doAuthorizedJsonGet(endpoint)
        return json.decodeFromString(DriveFileWire.serializer(), raw).toDriveFile()
    }

    override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> {
        val effectiveId = folderId.trim().ifEmpty { "root" }
        var q = "'${escapeDriveQuery(effectiveId)}' in parents and trashed = false"
        if (onlyFolders) {
            q += " and mimeType = '$FOLDER_MIME_TYPE'"
        }
        return listFiles(q, 1000)
    }

    suspend fun listFiles(query: String, pageSize: Int = 200): List<DriveFile> {
        val effectiveSize = if (pageSize in 1..1000) pageSize else 200
        val base = "${options.apiBaseUrl.trimEnd('/')}/files"
        val out = mutableListOf<DriveFile>()
        var pageToken = ""

        for (page in 0 until 100) {
            val qs = buildString {
                append("fields=").append(urlEncode("nextPageToken,files($DRIVE_FILE_FIELDS)"))
                append("&pageSize=").append(effectiveSize)
                append("&orderBy=").append(urlEncode("folder,name_natural"))
                append("&supportsAllDrives=true&includeItemsFromAllDrives=true")
                if (query.isNotBlank()) {
                    append("&q=").append(urlEncode(query))
                }
                if (pageToken.isNotBlank()) {
                    append("&pageToken=").append(urlEncode(pageToken))
                }
            }
            val raw = doAuthorizedJsonGet("$base?$qs")
            val parsed = json.decodeFromString(FileListResponseWire.serializer(), raw)
            parsed.files.forEach { out.add(it.toDriveFile()) }
            if (parsed.nextPageToken.isBlank()) break
            pageToken = parsed.nextPageToken
        }
        return out
    }

    override suspend fun browseFolder(folderId: String): FolderListing {
        val effectiveId = folderId.trim().ifEmpty { "root" }
        val current = if (effectiveId == "root") {
            runCatching { getFile("root") }.getOrElse {
                DriveFile(id = "root", name = "Мой Диск", mimeType = FOLDER_MIME_TYPE, isFolder = true)
            }
        } else {
            getFile(effectiveId)
        }
        val children = listChildren(effectiveId, onlyFolders = false)
        val folders = children.filter { it.isFolder }.sortedWith(driveFileComparator)
        val files = children.filter { !it.isFolder }.sortedWith(driveFileComparator)
        val cache = hashMapOf(current.id to current)
        val breadcrumbs = buildBreadcrumbs(current, cache)
        return FolderListing(
            current = current,
            breadcrumbs = breadcrumbs,
            folders = folders,
            files = files,
        )
    }

    override suspend fun createFolder(parentId: String, name: String): DriveFile {
        val cleanName = name.trim()
        require(cleanName.isNotEmpty()) { "Имя папки не может быть пустым" }
        val effectiveParent = parentId.trim().ifEmpty { "root" }
        val reqBody = json.encodeToString(
            CreateFolderRequestWire.serializer(),
            CreateFolderRequestWire(name = cleanName, mimeType = FOLDER_MIME_TYPE, parents = listOf(effectiveParent)),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files?fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        val raw = doAuthorizedRequest("POST", endpoint, reqBody, "application/json; charset=UTF-8")
        return json.decodeFromString(DriveFileWire.serializer(), raw).toDriveFile()
    }

    override suspend fun discoverFolders(): DiscoveryResult {
        val folderMetaCache = hashMapOf<String, DriveFile>()

        data class CandidateAcc(
            val id: String,
            var name: String,
            var score: Int,
            val reasons: MutableList<String> = mutableListOf(),
        )

        val booksMap = linkedMapOf<String, CandidateAcc>()

        fun addCandidate(target: MutableMap<String, CandidateAcc>, id: String, name: String, score: Int, reason: String) {
            if (id.isBlank()) return
            val existing = target[id]
            if (existing != null) {
                existing.score += score
                if (reason.isNotBlank() && reason !in existing.reasons) {
                    existing.reasons.add(reason)
                }
                if (existing.name.isBlank() && name.isNotBlank()) {
                    existing.name = name
                }
                return
            }
            target[id] = CandidateAcc(
                id = id,
                name = name,
                score = score,
                reasons = if (reason.isNotBlank()) mutableListOf(reason) else mutableListOf(),
            )
        }

        suspend fun resolveMeta(id: String): DriveFile? {
            if (id.isBlank()) return null
            folderMetaCache[id]?.let { return it }
            val meta = runCatching { getFile(id) }.getOrNull() ?: return null
            folderMetaCache[id] = meta
            if (meta.id.isNotBlank()) folderMetaCache[meta.id] = meta
            return meta
        }

        // 1. Named Books folders
        runCatching {
            listFiles(
                "trashed = false and mimeType = '$FOLDER_MIME_TYPE' and (name = 'Books' or name = 'Книги' or name = 'eBooks' or name = 'My Books' or name = 'Библиотека')",
                50,
            )
        }.getOrNull()?.forEach { f ->
            folderMetaCache[f.id] = f
            addCandidate(booksMap, f.id, f.name, 70, "Папка ${f.name}")
        }

        // 2. Actual book files
        runCatching {
            listFiles("trashed = false and (name contains '.fb2' or name contains '.epub')", 60)
        }.getOrNull()?.let { bookFiles ->
            val counts = hashMapOf<String, Int>()
            for (bf in bookFiles) {
                if (bf.isFolder || !BookMatcher.isSupportedDriveBookFile(bf.name)) continue
                bf.parents.forEach { pid -> counts[pid] = (counts[pid] ?: 0) + 1 }
            }
            for ((pid, count) in counts) {
                val meta = resolveMeta(pid)
                addCandidate(booksMap, pid, meta?.name ?: pid, 85 + minOf(count * 5, 50), "Найдены книги ($count)")
            }
        }

        suspend fun finalize(src: Map<String, CandidateAcc>): List<FolderCandidate> {
            return src.values.map { c ->
                val meta = resolveMeta(c.id)
                var path = c.name
                var name = c.name
                if (meta != null) {
                    if (name.isBlank() || name == c.id) name = meta.name
                    val crumbs = buildBreadcrumbs(meta, folderMetaCache)
                    if (crumbs.isNotEmpty()) {
                        path = crumbs.joinToString(" / ") { it.name }
                    }
                }
                FolderCandidate(
                    id = c.id,
                    name = name,
                    path = path,
                    reason = c.reasons.joinToString("; "),
                    score = c.score,
                )
            }.sortedWith(
                compareByDescending<FolderCandidate> { it.score }
                    .thenBy { it.path.lowercase(Locale.ROOT) },
            )
        }

        return DiscoveryResult(
            booksCandidates = finalize(booksMap),
        )
    }

    override suspend fun getStorageQuota(): TransportQuota {
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/about?fields=storageQuota(limit,usage)"
        val body = doAuthorizedJsonGet(endpoint)
        val payload = json.decodeFromString(AboutResponseWire.serializer(), body)
        val quota = payload.storageQuota ?: return TransportQuota(known = false)
        val used = quota.usage.toLongOrNull() ?: 0L
        val total = quota.limit.toLongOrNull() ?: 0L
        return TransportQuota(usedBytes = used, totalBytes = total, known = quota.limit.isNotBlank() || quota.usage.isNotBlank())
    }

    override suspend fun <T> openFileStream(fileId: String, reader: suspend (InputStream) -> T): T {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?alt=media&supportsAllDrives=true"
        var token = ensureValidToken()
        return withContext(Dispatchers.IO) {
            var lastEx: Throwable? = null
            for (attempt in 0 until 2) {
                val conn = openConnection(endpoint, "GET")
                conn.connectTimeout = 15_000
                conn.readTimeout = 300_000
                conn.setRequestProperty("Authorization", "Bearer $token")
                try {
                    val code = conn.responseCode
                    if (code == 401 && attempt == 0) {
                        conn.disconnect()
                        token = forceRefreshToken(token)
                        continue
                    }
                    if (code >= 400) {
                        throw parseApiError(conn, code)
                    }
                    return@withContext conn.inputStream.use { stream ->
                        reader(stream)
                    }
                } catch (ce: CancellationException) {
                    throw ce
                } catch (t: Throwable) {
                    lastEx = t
                    if (attempt == 0 && t is DriveApiException && t.statusCode == 401) {
                        token = forceRefreshToken(token)
                        continue
                    }
                    throw t
                } finally {
                    conn.disconnect()
                }
            }
            throw lastEx ?: IOException("Запрос к Google Drive не удался")
        }
    }

    override suspend fun uploadStream(
        parentId: String,
        name: String,
        mimeType: String,
        size: Long,
        streamProvider: () -> InputStream,
    ): DriveFile {
        val cleanName = name.trim()
        require(cleanName.isNotEmpty()) { "Имя файла не может быть пустым" }
        val effectiveParent = parentId.trim().ifEmpty { "root" }
        val effectiveMime = mimeType.ifBlank { "application/octet-stream" }
        val metaJson = json.encodeToString(
            UploadNewMetaWire.serializer(),
            UploadNewMetaWire(name = cleanName, parents = listOf(effectiveParent)),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.uploadBaseUrl.trimEnd('/')}/files?uploadType=resumable&fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        return uploadResumable(
            method = "POST",
            initUrl = endpoint,
            metaJson = metaJson,
            mimeType = effectiveMime,
            contentLength = size,
            streamProvider = streamProvider,
        )
    }

    override suspend fun updateFileStream(
        fileId: String,
        newName: String?,
        mimeType: String,
        size: Long,
        streamProvider: () -> InputStream,
    ): DriveFile {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val effectiveMime = mimeType.ifBlank { "application/octet-stream" }
        val metaJson = json.encodeToString(
            UpdateMetaWire.serializer(),
            UpdateMetaWire(name = newName?.trim()?.takeIf { it.isNotEmpty() }),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.uploadBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?uploadType=resumable&fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        return uploadResumable(
            method = "PATCH",
            initUrl = endpoint,
            metaJson = metaJson,
            mimeType = effectiveMime,
            contentLength = size,
            streamProvider = streamProvider,
        )
    }

    override suspend fun downloadBytes(fileId: String, maxBytes: Long): ByteArray {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val limit = if (maxBytes > 0L) maxBytes else 2L * 1024L * 1024L
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?alt=media&supportsAllDrives=true"

        return executeWithRetries {
            withAuthorizedConnection("GET", endpoint, null, null) { conn ->
                val baos = ByteArrayOutputStream()
                val buf = ByteArray(16 * 1024)
                conn.inputStream.use { input ->
                    var total = 0L
                    while (true) {
                        val read = input.read(buf)
                        if (read < 0) break
                        total += read
                        if (total > limit) {
                            throw IOException("Файл превышает лимит $limit байт")
                        }
                        baos.write(buf, 0, read)
                    }
                }
                baos.toByteArray()
            }
        }
    }

    override suspend fun downloadFileToPath(fileId: String, destFile: File) {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?alt=media&supportsAllDrives=true"

        executeWithRetries {
            withAuthorizedConnection("GET", endpoint, null, null, readTimeoutMs = 300_000) { conn ->
                storage.writeAtomically(destFile) { out ->
                    conn.inputStream.use { input ->
                        input.copyTo(out, bufferSize = 32 * 1024)
                    }
                }
            }
        }
    }

    override suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray): DriveFile {
        val cleanName = name.trim()
        require(cleanName.isNotEmpty()) { "Имя файла не может быть пустым" }
        val effectiveParent = parentId.trim().ifEmpty { "root" }
        val effectiveMime = mimeType.ifBlank { "application/octet-stream" }
        val metaJson = json.encodeToString(
            UploadNewMetaWire.serializer(),
            UploadNewMetaWire(name = cleanName, parents = listOf(effectiveParent)),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.uploadBaseUrl.trimEnd('/')}/files?uploadType=resumable&fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        return uploadResumable(
            method = "POST",
            initUrl = endpoint,
            metaJson = metaJson,
            mimeType = effectiveMime,
            contentLength = bytes.size.toLong(),
            streamProvider = { bytes.inputStream() },
        )
    }

    override suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String): DriveFile {
        val cleanName = remoteName.trim().ifEmpty { localFile.name }
        val effectiveParent = parentId.trim().ifEmpty { "root" }
        val effectiveMime = mimeType.ifBlank { "application/octet-stream" }
        val metaJson = json.encodeToString(
            UploadNewMetaWire.serializer(),
            UploadNewMetaWire(name = cleanName, parents = listOf(effectiveParent)),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.uploadBaseUrl.trimEnd('/')}/files?uploadType=resumable&fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        return uploadResumable(
            method = "POST",
            initUrl = endpoint,
            metaJson = metaJson,
            mimeType = effectiveMime,
            contentLength = localFile.length(),
            streamProvider = { localFile.inputStream() },
        )
    }

    override suspend fun updateFileContent(fileId: String, newName: String?, mimeType: String, bytes: ByteArray): DriveFile {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val effectiveMime = mimeType.ifBlank { "application/octet-stream" }
        val metaJson = json.encodeToString(
            UpdateMetaWire.serializer(),
            UpdateMetaWire(name = newName?.trim()?.takeIf { it.isNotEmpty() }),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.uploadBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?uploadType=resumable&fields=${urlEncode(DRIVE_FILE_FIELDS)}&supportsAllDrives=true"
        return uploadResumable(
            method = "PATCH",
            initUrl = endpoint,
            metaJson = metaJson,
            mimeType = effectiveMime,
            contentLength = bytes.size.toLong(),
            streamProvider = { bytes.inputStream() },
        )
    }

    override suspend fun moveFile(
        fileId: String,
        addParentId: String,
        removeParentId: String,
        newName: String?,
    ): DriveFile {
        val cleanId = fileId.trim()
        require(cleanId.isNotEmpty()) { "Пустой fileId" }
        val qs = buildString {
            append("fields=").append(urlEncode(DRIVE_FILE_FIELDS))
            append("&supportsAllDrives=true")
            if (addParentId.isNotBlank()) {
                append("&addParents=").append(urlEncode(addParentId.trim()))
            }
            if (removeParentId.isNotBlank()) {
                append("&removeParents=").append(urlEncode(removeParentId.trim()))
            }
        }
        val metaJson = json.encodeToString(
            UpdateMetaWire.serializer(),
            UpdateMetaWire(name = newName?.trim()?.takeIf { it.isNotEmpty() }),
        ).toByteArray(StandardCharsets.UTF_8)
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?$qs"
        val raw = doAuthorizedRequest("PATCH", endpoint, metaJson, "application/json; charset=UTF-8")
        return json.decodeFromString(DriveFileWire.serializer(), raw).toDriveFile()
    }

    override suspend fun deleteFile(fileId: String) {
        val cleanId = fileId.trim()
        if (cleanId.isEmpty()) return
        val endpoint = "${options.apiBaseUrl.trimEnd('/')}/files/${pathEscape(cleanId)}?supportsAllDrives=true"
        executeWithRetries {
            val token = ensureValidToken()
            withContext(Dispatchers.IO) {
                var currentToken = token
                repeat(2) { attempt ->
                    val conn = openConnection(endpoint, "DELETE")
                    conn.setRequestProperty("Authorization", "Bearer $currentToken")
                    try {
                        val code = conn.responseCode
                        if (code == 401 && attempt == 0) {
                            conn.disconnect()
                            currentToken = forceRefreshToken(currentToken)
                            return@repeat
                        }
                        if (code == 404 || code == 204 || code == 200) {
                            return@withContext
                        }
                        throw parseApiError(conn, code)
                    } finally {
                        conn.disconnect()
                    }
                }
            }
        }
    }

    private suspend fun uploadResumable(
        method: String,
        initUrl: String,
        metaJson: ByteArray,
        mimeType: String,
        contentLength: Long,
        streamProvider: () -> InputStream,
    ): DriveFile {
        val uploadSessionUrl = withAuthorizedConnection(
            method = method,
            endpoint = initUrl,
            body = metaJson,
            contentType = "application/json; charset=UTF-8",
            extraHeaders = buildMap {
                put("X-Upload-Content-Type", mimeType)
                if (contentLength >= 0L) {
                    put("X-Upload-Content-Length", contentLength.toString())
                }
            },
        ) { conn ->
            val loc = conn.getHeaderField("Location")?.trim().orEmpty()
            if (loc.isEmpty()) {
                throw IOException("Google Drive API не вернул заголовок Location для загрузки")
            }
            URI(initUrl).resolve(loc).toString()
        }

        val tok = ensureValidToken()
        return withContext(Dispatchers.IO) {
            val putConn = openConnection(uploadSessionUrl, "PUT")
            putConn.connectTimeout = 20_000
            putConn.readTimeout = 300_000
            putConn.setRequestProperty("Content-Type", mimeType)
            putConn.setRequestProperty("Authorization", "Bearer $tok")
            if (contentLength >= 0L) {
                putConn.setFixedLengthStreamingMode(contentLength)
            } else {
                putConn.setChunkedStreamingMode(64 * 1024)
            }
            putConn.doOutput = true
            try {
                putConn.outputStream.use { out ->
                    streamProvider().use { input ->
                        input.copyTo(out, bufferSize = 32 * 1024)
                    }
                }
                val code = putConn.responseCode
                if (code >= 400) {
                    throw parseApiError(putConn, code)
                }
                val respBody = putConn.inputStream.readBytes().toString(StandardCharsets.UTF_8)
                json.decodeFromString(DriveFileWire.serializer(), respBody).toDriveFile()
            } finally {
                putConn.disconnect()
            }
        }
    }

    private suspend fun buildBreadcrumbs(
        leaf: DriveFile,
        cache: MutableMap<String, DriveFile>,
    ): List<DriveBreadcrumb> {
        val chain = mutableListOf<DriveBreadcrumb>()
        val seen = hashSetOf<String>()
        var current: DriveFile? = leaf
        repeat(16) {
            val item = current ?: return@repeat
            if (!seen.add(item.id)) return@repeat
            chain.add(DriveBreadcrumb(id = item.id, name = item.name))
            val parentId = item.parents.firstOrNull().orEmpty()
            if (parentId.isBlank()) return@repeat
            val parentMeta = cache[parentId] ?: runCatching { getFile(parentId) }.getOrNull()?.also {
                cache[parentId] = it
            } ?: return@repeat
            current = parentMeta
        }
        return chain.reversed()
    }

    private suspend fun doAuthorizedJsonGet(endpoint: String): String =
        doAuthorizedRequest("GET", endpoint, null, null)

    private suspend fun doAuthorizedRequest(
        method: String,
        endpoint: String,
        body: ByteArray?,
        contentType: String?,
    ): String {
        return executeWithRetries {
            withAuthorizedConnection(method, endpoint, body, contentType) { conn ->
                conn.inputStream.readBytes().toString(StandardCharsets.UTF_8)
            }
        }
    }

    private suspend fun <T> withAuthorizedConnection(
        method: String,
        endpoint: String,
        body: ByteArray?,
        contentType: String?,
        extraHeaders: Map<String, String> = emptyMap(),
        readTimeoutMs: Int = 45_000,
        block: (HttpURLConnection) -> T,
    ): T {
        var token = ensureValidToken()
        return withContext(Dispatchers.IO) {
            var lastEx: Throwable? = null
            for (attempt in 0 until 2) {
                val conn = openConnection(endpoint, method)
                conn.connectTimeout = 15_000
                conn.readTimeout = readTimeoutMs
                conn.setRequestProperty("Authorization", "Bearer $token")
                if (body != null && !contentType.isNullOrBlank()) {
                    conn.setRequestProperty("Content-Type", contentType)
                }
                extraHeaders.forEach { (k, v) -> conn.setRequestProperty(k, v) }
                try {
                    if (body != null) {
                        conn.doOutput = true
                        conn.outputStream.use { it.write(body) }
                    }
                    val code = conn.responseCode
                    if (code == 401 && attempt == 0) {
                        conn.disconnect()
                        token = forceRefreshToken(token)
                        continue
                    }
                    if (code >= 400) {
                        throw parseApiError(conn, code)
                    }
                    return@withContext block(conn)
                } catch (t: Throwable) {
                    lastEx = t
                    if (attempt == 0 && t is DriveApiException && t.statusCode == 401) {
                        token = forceRefreshToken(token)
                        continue
                    }
                    throw t
                } finally {
                    conn.disconnect()
                }
            }
            throw lastEx ?: IOException("Запрос к Google Drive не удался")
        }
    }

    private suspend fun <T> executeWithRetries(block: suspend () -> T): T {
        var lastErr: Throwable? = null
        for (attempt in 0 until 3) {
            if (attempt > 0) {
                val delayMs = (600L shl (attempt - 1)) + secureRandom.nextInt(350)
                delay(delayMs)
            }
            try {
                return block()
            } catch (ce: CancellationException) {
                throw ce
            } catch (t: Throwable) {
                lastErr = t
                if (!isRetryableError(t) || attempt == 2) {
                    throw t
                }
            }
        }
        throw lastErr ?: IOException("Сетевая ошибка")
    }

    private fun isRetryableError(t: Throwable): Boolean {
        return when (t) {
            is DriveApiException -> t.statusCode == 429 || t.statusCode >= 500
            is IOException -> true
            else -> false
        }
    }

    private fun openConnection(url: String, method: String): HttpURLConnection {
        val conn = URL(url).openConnection() as HttpURLConnection
        if (method == "PATCH") {
            // HttpURLConnection supports PATCH via reflection or X-HTTP-Method-Override fallback on older stacks,
            // though Android API 26+ OkHttp-backed HttpURLConnection supports PATCH directly if set via reflection or fallback.
            runCatching {
                conn.requestMethod = "PATCH"
            }.onFailure {
                conn.requestMethod = "POST"
                conn.setRequestProperty("X-HTTP-Method-Override", "PATCH")
            }
        } else {
            conn.requestMethod = method
        }
        return conn
    }

    private fun parseApiError(conn: HttpURLConnection, statusCode: Int): DriveApiException {
        val raw = runCatching { conn.errorStream?.readBytes()?.toString(StandardCharsets.UTF_8) }.getOrNull().orEmpty()
        val parsed = runCatching { json.decodeFromString(DriveErrorEnvelopeWire.serializer(), raw) }.getOrNull()
        val code = parsed?.error?.errors?.firstOrNull()?.reason.orEmpty()
        val msg = parsed?.error?.message?.takeIf { it.isNotBlank() } ?: raw.ifBlank { "HTTP $statusCode" }
        val retryAfterMs = conn.getHeaderField("Retry-After")
            ?.trim()
            ?.toLongOrNull()
            ?.takeIf { it > 0L }
            ?.times(1000L)
        return DriveApiException(
            statusCode = statusCode,
            errorCode = code,
            message = "Google API ($statusCode): $msg",
            retryAfterMs = retryAfterMs,
        )
    }

    private suspend fun exchangeCode(
        clientId: String,
        clientSecret: String,
        code: String,
        redirectUri: String,
        codeVerifier: String,
    ): DriveToken {
        val params = linkedMapOf(
            "code" to code,
            "client_id" to clientId,
            "redirect_uri" to redirectUri,
            "grant_type" to "authorization_code",
            "code_verifier" to codeVerifier,
        )
        if (clientSecret.isNotBlank()) {
            params["client_secret"] = clientSecret
        }
        val res = postTokenForm(params)
        if (res.exception != null) throw res.exception
        return res.token ?: throw IOException("Google OAuth не вернул токен")
    }

    private data class TokenPostResult(
        val token: DriveToken? = null,
        val errorCode: String? = null,
        val statusCode: Int = 200,
        val exception: Throwable? = null,
    )

    private suspend fun postTokenForm(params: Map<String, String>): TokenPostResult = withContext(Dispatchers.IO) {
        val formBody = params.entries.joinToString("&") { (k, v) -> "${urlEncode(k)}=${urlEncode(v)}" }
        val conn = openConnection(options.tokenUrl, "POST")
        conn.connectTimeout = 15_000
        conn.readTimeout = 20_000
        conn.setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
        conn.doOutput = true
        try {
            conn.outputStream.use { it.write(formBody.toByteArray(StandardCharsets.UTF_8)) }
            val code = conn.responseCode
            val stream = if (code < 400) conn.inputStream else conn.errorStream
            val body = stream?.readBytes()?.toString(StandardCharsets.UTF_8).orEmpty()
            val payload = runCatching { json.decodeFromString(TokenResponseWire.serializer(), body) }
                .getOrElse { err ->
                    return@withContext TokenPostResult(
                        statusCode = code,
                        exception = IOException("Разбор ответа OAuth (HTTP $code): ${err.message}"),
                    )
                }
            if (code >= 400 || payload.error.isNotBlank()) {
                val errCode = payload.error.ifBlank { "http_$code" }
                val msg = payload.errorDescription.ifBlank { payload.error }.ifBlank { body }
                return@withContext TokenPostResult(
                    errorCode = errCode,
                    statusCode = code,
                    exception = DriveApiException(code, errCode, "Google OAuth ($errCode): $msg"),
                )
            }
            if (payload.accessToken.isBlank()) {
                return@withContext TokenPostResult(
                    statusCode = code,
                    exception = IOException("Сервер OAuth не вернул access_token"),
                )
            }
            val now = options.nowMs()
            val expiresIn = if (payload.expiresIn > 0L) payload.expiresIn else 3600L
            TokenPostResult(
                token = DriveToken(
                    accessToken = payload.accessToken,
                    refreshToken = payload.refreshToken,
                    tokenType = payload.tokenType.ifBlank { "Bearer" },
                    scope = payload.scope,
                    expiryUnixMs = now + expiresIn * 1000L,
                    obtainedAtMs = now,
                ),
            )
        } finally {
            conn.disconnect()
        }
    }

    private fun awaitLoopbackCode(serverSocket: ServerSocket, expectedState: String): String {
        while (true) {
            val client = serverSocket.accept()
            client.use { sock ->
                sock.soTimeout = 10_000
                val reader = BufferedReader(InputStreamReader(sock.getInputStream(), StandardCharsets.UTF_8))
                val requestLine = reader.readLine().orEmpty()
                // Drain headers
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) break
                }
                val parts = requestLine.split(' ')
                val method = parts.getOrNull(0).orEmpty()
                val rawTarget = parts.getOrNull(1).orEmpty()
                val path = rawTarget.substringBefore('?')
                if (method != "GET" || !path.startsWith("/callback")) {
                    writeHttpHtml(sock, 404, false, "Ожидается OAuth callback...")
                    return@use
                }

                val query = parseQueryParams(rawTarget.substringAfter('?', ""))
                val gotState = query["state"].orEmpty()
                val stateValid = MessageDigest.isEqual(
                    gotState.toByteArray(StandardCharsets.UTF_8),
                    expectedState.toByteArray(StandardCharsets.UTF_8),
                )
                if (!stateValid) {
                    writeHttpHtml(sock, 400, false, "Ошибка проверки параметра state. Закройте вкладку и повторите вход в MyReader.")
                    throw SecurityException("Несовпадение OAuth state")
                }
                val errCode = query["error"].orEmpty()
                if (errCode.isNotEmpty()) {
                    val desc = query["error_description"].orEmpty()
                    writeHttpHtml(sock, 200, false, "Доступ отклонён ($errCode). $desc")
                    throw IOException("OAuth ошибка $errCode: $desc")
                }
                val code = query["code"].orEmpty()
                if (code.isEmpty()) {
                    writeHttpHtml(sock, 400, false, "Отсутствует authorization code. Повторите вход в «Источник».")
                    throw IOException("Google не вернул authorization code")
                }
                writeHttpHtml(sock, 200, true, "Авторизация Google Drive завершена! Вернитесь в приложение «Источник».")
                return code
            }
        }
    }

    private fun writeHttpHtml(socket: java.net.Socket, statusCode: Int, ok: Boolean, message: String) {
        val statusText = when (statusCode) {
            200 -> "OK"
            400 -> "Bad Request"
            else -> "Not Found"
        }
        val title = if (ok) "Источник — Google Drive подключён" else "Источник — Ошибка авторизации"
        val badgeColor = if (ok) "#1A6B3C" else "#B42318"
        val badgeBg = if (ok) "#E9F6EE" else "#FEECEC"
        val badgeText = if (ok) "Успешно" else "Ошибка"
        val safeMsg = escapeHtml(message)
        val html = """
            <!DOCTYPE html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
            <title>$title</title>
            <style>body{font-family:sans-serif;background:#1E1813;color:#FBF8F1;margin:0;display:grid;place-items:center;min-height:100vh;padding:16px}
            .card{background:#FBF8F1;color:#24211E;border-radius:14px;padding:24px;max-width:420px;text-align:center;border:1px solid #C9A25B}
            .badge{display:inline-block;padding:4px 12px;border-radius:999px;background:$badgeBg;color:$badgeColor;font-weight:700;font-size:13px;margin-bottom:10px}
            </style></head><body><div class="card"><div class="badge">$badgeText</div><h2>Источник</h2><p>$safeMsg</p></div></body></html>
        """.trimIndent()
        val bodyBytes = html.toByteArray(StandardCharsets.UTF_8)
        val header = "HTTP/1.1 $statusCode $statusText\r\nContent-Type: text/html; charset=utf-8\r\nCache-Control: no-store\r\nContent-Length: ${bodyBytes.size}\r\nConnection: close\r\n\r\n"
        runCatching {
            val os = socket.getOutputStream()
            os.write(header.toByteArray(StandardCharsets.US_ASCII))
            os.write(bodyBytes)
            os.flush()
        }
    }

    private fun buildAuthUrl(
        clientId: String,
        redirectUri: String,
        state: String,
        codeChallenge: String,
        forceAccountSelect: Boolean,
    ): String {
        val prompt = if (forceAccountSelect) "consent select_account" else "consent"
        val sep = if ('?' in options.authUrl) '&' else '?'
        return buildString {
            append(options.authUrl)
            append(sep)
            append("client_id=").append(urlEncode(clientId))
            append("&redirect_uri=").append(urlEncode(redirectUri))
            append("&response_type=code")
            append("&scope=").append(urlEncode(DRIVE_SCOPE))
            append("&state=").append(urlEncode(state))
            append("&code_challenge=").append(urlEncode(codeChallenge))
            append("&code_challenge_method=S256")
            append("&access_type=offline")
            append("&prompt=").append(urlEncode(prompt))
        }
    }

    private fun randomBase64Url(byteLen: Int): String {
        val buf = ByteArray(byteLen)
        secureRandom.nextBytes(buf)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(buf)
    }

    private fun pkceChallengeS256(verifier: String): String {
        val sum = MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray(StandardCharsets.US_ASCII))
        return Base64.getUrlEncoder().withoutPadding().encodeToString(sum)
    }

    private fun isPermanentOAuthError(code: String): Boolean =
        code in setOf("invalid_grant", "unauthorized_client", "invalid_client", "deleted_client")

    private fun parseQueryParams(rawQuery: String): Map<String, String> {
        if (rawQuery.isBlank()) return emptyMap()
        val out = linkedMapOf<String, String>()
        for (pair in rawQuery.split('&')) {
            if (pair.isEmpty()) continue
            val idx = pair.indexOf('=')
            val key = if (idx >= 0) pair.substring(0, idx) else pair
            val valRaw = if (idx >= 0) pair.substring(idx + 1) else ""
            val kDec = runCatching { URLDecoder.decode(key, "UTF-8") }.getOrDefault(key)
            val vDec = runCatching { URLDecoder.decode(valRaw, "UTF-8") }.getOrDefault(valRaw)
            out[kDec] = vDec
        }
        return out
    }

    private fun urlEncode(value: String): String =
        URLEncoder.encode(value, "UTF-8").replace("+", "%20")

    private fun pathEscape(segment: String): String =
        urlEncode(segment)

    private fun escapeDriveQuery(value: String): String =
        value.replace("\\", "\\\\").replace("'", "\\'")

    private fun escapeHtml(text: String): String =
        text.replace("&", "&amp;")
            .replace("<", "&lt;")
            .replace(">", "&gt;")
            .replace("\"", "&quot;")

    @Serializable
    private data class DriveFileWire(
        val id: String = "",
        val name: String = "",
        val mimeType: String = "",
        val size: String = "",
        val md5Checksum: String = "",
        val modifiedTime: String = "",
        val parents: List<String> = emptyList(),
        val trashed: Boolean = false,
    ) {
        fun toDriveFile(): DriveFile {
            val sizeVal = size.toLongOrNull() ?: 0L
            val modMs = if (modifiedTime.isNotBlank()) {
                runCatching { Instant.parse(modifiedTime).toEpochMilli() }.getOrDefault(0L)
            } else 0L
            return DriveFile(
                id = id,
                name = name,
                mimeType = mimeType,
                size = sizeVal,
                md5Checksum = md5Checksum.trim().lowercase(Locale.ROOT),
                modifiedTime = modifiedTime,
                modifiedMs = modMs,
                parents = parents,
                trashed = trashed,
                isFolder = mimeType == FOLDER_MIME_TYPE,
            )
        }
    }

    @Serializable
    private data class FileListResponseWire(
        val nextPageToken: String = "",
        val files: List<DriveFileWire> = emptyList(),
    )

    @Serializable
    private data class AboutResponseWire(
        val user: AboutUserWire? = null,
        val storageQuota: AboutStorageQuotaWire? = null,
    )

    @Serializable
    private data class AboutStorageQuotaWire(
        val limit: String = "",
        val usage: String = "",
    )

    @Serializable
    private data class AboutUserWire(
        val displayName: String = "",
        val emailAddress: String = "",
    )

    @Serializable
    private data class CreateFolderRequestWire(
        val name: String,
        val mimeType: String,
        val parents: List<String>,
    )

    @Serializable
    private data class UploadNewMetaWire(
        val name: String,
        val parents: List<String>,
    )

    @Serializable
    private data class UpdateMetaWire(
        val name: String? = null,
    )

    @Serializable
    private data class TokenResponseWire(
        @SerialName("access_token") val accessToken: String = "",
        @SerialName("refresh_token") val refreshToken: String = "",
        @SerialName("token_type") val tokenType: String = "",
        val scope: String = "",
        @SerialName("expires_in") val expiresIn: Long = 0L,
        val error: String = "",
        @SerialName("error_description") val errorDescription: String = "",
    )

    @Serializable
    private data class DriveErrorEnvelopeWire(
        val error: DriveErrorDetailWire? = null,
    )

    @Serializable
    private data class DriveErrorDetailWire(
        val message: String = "",
        val errors: List<DriveErrorItemWire> = emptyList(),
    )

    @Serializable
    private data class DriveErrorItemWire(
        val reason: String = "",
    )

    companion object {
        const val DRIVE_SCOPE = "https://www.googleapis.com/auth/drive"
        const val FOLDER_MIME_TYPE = "application/vnd.google-apps.folder"
        const val DRIVE_FILE_FIELDS = "id,name,mimeType,size,md5Checksum,modifiedTime,parents,trashed"

        private val driveFileComparator = Comparator<DriveFile> { a, b ->
            if (a.isFolder != b.isFolder) return@Comparator if (a.isFolder) -1 else 1
            a.name.lowercase(Locale.ROOT).compareTo(b.name.lowercase(Locale.ROOT))
        }
    }
}
