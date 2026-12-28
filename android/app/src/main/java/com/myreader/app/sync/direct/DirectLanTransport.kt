package com.myreader.app.sync.direct

import com.myreader.app.sync.SyncCredentialStore
import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportCapabilities
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.TransportQuota
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.io.IOException
import java.io.InputStream
import java.net.SocketTimeoutException
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicLong
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLException

/**
 * Zero-dependency [SyncTransport] implementation for direct LAN Wi-Fi synchronization
 * against the desktop `internal/directsync/` hub over pinned TLS + Bearer auth.
 */
class DirectLanTransport(
    private val configProvider: () -> DirectConnectionConfig?,
    private val onConfigUpdated: ((DirectConnectionConfig) -> Unit)? = null,
    private val endpointRediscoverer: (suspend (deviceId: String) -> Pair<String, Int>?)? = null,
    private val connectTimeoutMs: Int = PinnedTlsClient.DEFAULT_CONNECT_TIMEOUT_MS,
    private val readTimeoutMs: Int = PinnedTlsClient.DEFAULT_READ_TIMEOUT_MS,
    private val json: Json = defaultJson,
) : SyncTransport {

    constructor(
        credentialStore: SyncCredentialStore,
        endpointRediscoverer: (suspend (deviceId: String) -> Pair<String, Int>?)? = null,
        connectTimeoutMs: Int = PinnedTlsClient.DEFAULT_CONNECT_TIMEOUT_MS,
        readTimeoutMs: Int = PinnedTlsClient.DEFAULT_READ_TIMEOUT_MS,
    ) : this(
        configProvider = { loadConfig(credentialStore) },
        onConfigUpdated = { updated -> saveConfig(credentialStore, updated) },
        endpointRediscoverer = endpointRediscoverer,
        connectTimeoutMs = connectTimeoutMs,
        readTimeoutMs = readTimeoutMs,
    )

    private val lastRediscoveryAttemptMs = AtomicLong(0L)

    override val id: String = SyncProfileStore.TRANSPORT_DIRECT
    override val displayName: String = "Прямая связь по Wi-Fi"
    override val capabilities: TransportCapabilities = TransportCapabilities(
        contentMd5 = true,
        contentSha256 = true,
        quota = true,
        conditionalWrite = true,
        nativeMove = true,
    )

    fun isConfigured(): Boolean = configProvider()?.isConfigured == true

    suspend fun pairWithQr(
        qr: DirectPairingQrPayload,
        clientDeviceId: String,
        clientName: String,
    ): DirectConnectionConfig = withContext(Dispatchers.IO) {
        require(qr.ip.isNotBlank() && qr.port > 0 && qr.pairToken.isNotBlank() && qr.certFp.isNotBlank()) {
            "Некорректный QR-код подключения"
        }
        val req = DirectPairExchangeRequest(
            pairToken = qr.pairToken.trim(),
            clientDeviceId = clientDeviceId.trim(),
            clientName = clientName.trim(),
        )
        val resp = postPair(qr.ip.trim(), qr.port, qr.certFp, req)
        val cfg = DirectConnectionConfig(
            host = qr.ip.trim(),
            port = qr.port,
            deviceId = resp.deviceId.ifBlank { qr.deviceId },
            deviceName = resp.deviceName.ifBlank { qr.deviceName },
            certFp = PinnedTlsClient.normalizeFingerprint(resp.certFp.ifBlank { qr.certFp }),
            sharedSecret = resp.sharedSecret,
            sas = resp.sas.ifBlank { PinnedTlsClient.formatSas(qr.certFp) },
        )
        onConfigUpdated?.invoke(cfg)
        cfg
    }

    suspend fun pairWithCode(
        host: String,
        port: Int,
        code: String,
        expectedCertFp: String,
        clientDeviceId: String,
        clientName: String,
    ): DirectConnectionConfig = withContext(Dispatchers.IO) {
        val cleanHost = host.trim()
        require(cleanHost.isNotBlank() && port in 1..65535) { "Укажите корректный адрес и порт компьютера" }
        require(code.trim().length == 6) { "Введите 6-значный код с компьютера" }

        val req = DirectPairExchangeRequest(
            code = code.trim(),
            clientDeviceId = clientDeviceId.trim(),
            clientName = clientName.trim(),
        )
        val resp = postPair(cleanHost, port, expectedCertFp, req)
        val fp = PinnedTlsClient.normalizeFingerprint(resp.certFp.ifBlank { expectedCertFp })
        val cfg = DirectConnectionConfig(
            host = cleanHost,
            port = port,
            deviceId = resp.deviceId,
            deviceName = resp.deviceName,
            certFp = fp,
            sharedSecret = resp.sharedSecret,
            sas = resp.sas.ifBlank { PinnedTlsClient.formatSas(fp) },
        )
        onConfigUpdated?.invoke(cfg)
        cfg
    }

    suspend fun notifySyncFinished() {
        val cfg = requireConfig()
        withContext(Dispatchers.IO) {
            runCatching {
                executeAuthorized(cfg, "POST", "$API_PREFIX/notify") { _, code, errBody ->
                    if (code !in 200..299) {
                        throw mapHttpError(code, errBody)
                    }
                }
            }
        }
    }

    override suspend fun ping(): TransportQuota = withContext(Dispatchers.IO) {
        val cfg = requireConfig()
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(activeCfg, "GET", "$API_PREFIX/ping") { bodyText, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
                val dto = json.decodeFromString(DirectPingResponse.serializer(), bodyText)
                TransportQuota(
                    usedBytes = dto.usedBytes,
                    totalBytes = dto.totalBytes,
                    known = dto.quotaKnown,
                )
            }
        }
    }

    override suspend fun ensureDir(relDir: String) = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelDir(relDir)
        val cfg = requireConfig()
        val path = "$API_PREFIX/dir?path=${encodeQuery(clean)}"
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(activeCfg, "POST", path) { _, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
            }
        }
    }

    override suspend fun list(relDir: String): List<RemoteFile> = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelDir(relDir)
        val cfg = requireConfig()
        val path = "$API_PREFIX/list?dir=${encodeQuery(clean)}"
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(activeCfg, "GET", path) { bodyText, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
                val dto = json.decodeFromString(DirectListResponse.serializer(), bodyText)
                dto.items.map { it.toRemoteFile() }
            }
        }
    }

    override suspend fun stat(relPath: String): RemoteFile = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        val cfg = requireConfig()
        val path = "$API_PREFIX/stat?path=${encodeQuery(clean)}"
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(activeCfg, "GET", path) { bodyText, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
                json.decodeFromString(DirectRemoteFileDto.serializer(), bodyText).toRemoteFile()
            }
        }
    }

    override suspend fun <T> open(
        relPath: String,
        reader: suspend (InputStream, RemoteFile) -> T,
    ): T = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        val cfg = requireConfig()
        val url = "${cfg.baseUrl()}$API_PREFIX/file?path=${encodeQuery(clean)}"
        val conn = openAuthorizedConnection(url, cfg, "GET")
        try {
            val code = conn.responseCode
            if (code !in 200..299) {
                val errBody = readStreamText(conn.errorStream)
                throw mapHttpError(code, errBody)
            }
            val (_, base) = TransportPath.splitDirBase(clean)
            val modMs = conn.getHeaderField("X-File-ModTime")?.toLongOrNull() ?: 0L
            val meta = RemoteFile(
                path = clean,
                name = base,
                size = conn.contentLengthLong,
                md5 = conn.getHeaderField("X-File-MD5").orEmpty(),
                sha256 = conn.getHeaderField("X-File-SHA256").orEmpty(),
                modTimeMs = modMs,
                etag = conn.getHeaderField("ETag").orEmpty(),
                isDir = false,
            )
            conn.inputStream.use { stream ->
                reader(stream, meta)
            }
        } catch (err: Throwable) {
            throw translateNetworkError(err, cfg)
        } finally {
            conn.disconnect()
        }
    }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        val cfg = requireConfig()
        val url = "${cfg.baseUrl()}$API_PREFIX/file?path=${encodeQuery(clean)}"
        val conn = openAuthorizedConnection(url, cfg, "PUT")
        try {
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/octet-stream")
            if (options.ifMatchETag.isNotBlank()) {
                conn.setRequestProperty("If-Match", options.ifMatchETag)
            }
            if (size >= 0L) {
                conn.setFixedLengthStreamingMode(size)
            } else {
                conn.setChunkedStreamingMode(0)
            }
            conn.outputStream.use { out ->
                bodyProvider().use { input ->
                    input.copyTo(out)
                }
            }
            val code = conn.responseCode
            if (code !in 200..299) {
                val errBody = readStreamText(conn.errorStream)
                throw mapHttpError(code, errBody)
            }
            val bodyText = readStreamText(conn.inputStream)
            json.decodeFromString(DirectRemoteFileDto.serializer(), bodyText).toRemoteFile()
        } catch (err: Throwable) {
            throw translateNetworkError(err, cfg)
        } finally {
            conn.disconnect()
        }
    }

    override suspend fun move(srcPath: String, dstPath: String) = withContext(Dispatchers.IO) {
        val srcClean = TransportPath.cleanRelPath(srcPath)
        val dstClean = TransportPath.cleanRelPath(dstPath)
        val cfg = requireConfig()
        val payload = json.encodeToString(DirectMoveRequest.serializer(), DirectMoveRequest(srcClean, dstClean))
            .toByteArray(StandardCharsets.UTF_8)
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(
                cfg = activeCfg,
                method = "POST",
                pathAndQuery = "$API_PREFIX/move",
                bodyBytes = payload,
                contentType = "application/json; charset=utf-8",
            ) { _, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
            }
        }
    }

    override suspend fun delete(relPath: String) = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        val cfg = requireConfig()
        val path = "$API_PREFIX/file?path=${encodeQuery(clean)}"
        executeWithRediscovery(cfg) { activeCfg ->
            executeAuthorized(activeCfg, "DELETE", path) { _, code, errBody ->
                if (code !in 200..299) throw mapHttpError(code, errBody)
            }
        }
    }

    private fun postPair(
        host: String,
        port: Int,
        certFp: String,
        req: DirectPairExchangeRequest,
    ): DirectPairExchangeResponse {
        val url = "https://${host.trim()}:$port$API_PREFIX/pair"
        val conn = PinnedTlsClient.openPinnedConnection(
            urlString = url,
            expectedCertFp = certFp,
            connectTimeoutMs = connectTimeoutMs,
            readTimeoutMs = readTimeoutMs,
        )
        return try {
            conn.requestMethod = "POST"
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/json; charset=utf-8")
            val raw = json.encodeToString(DirectPairExchangeRequest.serializer(), req).toByteArray(StandardCharsets.UTF_8)
            conn.setFixedLengthStreamingMode(raw.size)
            conn.outputStream.use { it.write(raw) }

            val code = conn.responseCode
            if (code !in 200..299) {
                val errBody = readStreamText(conn.errorStream)
                throw mapPairHttpError(code, errBody)
            }
            val okBody = readStreamText(conn.inputStream)
            json.decodeFromString(DirectPairExchangeResponse.serializer(), okBody)
        } catch (err: Throwable) {
            when (err) {
                is TransportException -> throw err
                is SocketTimeoutException -> throw TransportException.Offline(
                    "Компьютер не отвечает (10 с). Проверьте, что оба устройства в одной домашней Wi-Fi сети, а Брандмауэр Windows разрешает доступ.",
                    err,
                )
                is SSLException -> throw TransportException.Unauthorized("Проверка сертификата компьютера не пройдена", err)
                is IOException -> throw TransportException.Offline(
                    "Не удалось подключиться к компьютеру. Проверьте Wi-Fi, гостевую сеть и изоляцию клиентов на роутере.",
                    err,
                )
                else -> throw err
            }
        } finally {
            conn.disconnect()
        }
    }

    private suspend fun <T> executeWithRediscovery(
        cfg: DirectConnectionConfig,
        block: (DirectConnectionConfig) -> T,
    ): T {
        return try {
            block(cfg)
        } catch (offline: TransportException.Offline) {
            val updated = tryRediscover(cfg)
            if (updated != null && (updated.host != cfg.host || updated.port != cfg.port)) {
                block(updated)
            } else {
                throw offline
            }
        }
    }

    private suspend fun tryRediscover(cfg: DirectConnectionConfig): DirectConnectionConfig? {
        val rediscover = endpointRediscoverer ?: return null
        if (cfg.deviceId.isBlank()) return null
        val now = System.currentTimeMillis()
        val prev = lastRediscoveryAttemptMs.get()
        if (now - prev < REDISCOVERY_COOLDOWN_MS) return null
        if (!lastRediscoveryAttemptMs.compareAndSet(prev, now)) return null

        val found = runCatching { rediscover(cfg.deviceId) }.getOrNull() ?: return null
        val next = cfg.copy(host = found.first, port = found.second)
        onConfigUpdated?.invoke(next)
        return next
    }

    private fun <T> executeAuthorized(
        cfg: DirectConnectionConfig,
        method: String,
        pathAndQuery: String,
        bodyBytes: ByteArray? = null,
        contentType: String? = null,
        handle: (bodyText: String, code: Int, errBody: String) -> T,
    ): T {
        val conn = openAuthorizedConnection("${cfg.baseUrl()}$pathAndQuery", cfg, method)
        return try {
            if (bodyBytes != null) {
                conn.doOutput = true
                if (!contentType.isNullOrBlank()) {
                    conn.setRequestProperty("Content-Type", contentType)
                }
                conn.setFixedLengthStreamingMode(bodyBytes.size)
                conn.outputStream.use { it.write(bodyBytes) }
            }
            val code = conn.responseCode
            if (code in 200..299) {
                val okText = readStreamText(conn.inputStream)
                handle(okText, code, "")
            } else {
                val errText = readStreamText(conn.errorStream)
                handle("", code, errText)
            }
        } catch (err: Throwable) {
            throw translateNetworkError(err, cfg)
        } finally {
            conn.disconnect()
        }
    }

    private fun openAuthorizedConnection(
        urlString: String,
        cfg: DirectConnectionConfig,
        method: String,
    ): HttpsURLConnection {
        val conn = PinnedTlsClient.openPinnedConnection(
            urlString = urlString,
            expectedCertFp = cfg.certFp,
            connectTimeoutMs = connectTimeoutMs,
            readTimeoutMs = readTimeoutMs,
        )
        conn.requestMethod = method
        conn.setRequestProperty("Authorization", "Bearer ${cfg.sharedSecret}")
        return conn
    }

    private fun translateNetworkError(err: Throwable, cfg: DirectConnectionConfig): Throwable {
        if (err is TransportException) return err
        return when (err) {
            is SocketTimeoutException -> TransportException.Offline(
                "Компьютер (${cfg.host}:${cfg.port}) не отвечает. Проверьте Wi-Fi, Брандмауэр Windows и изоляцию клиентов на роутере.",
                err,
            )
            is SSLException -> TransportException.Unauthorized(
                "Сертификат компьютера изменился или не прошёл проверку",
                err,
            )
            is IOException -> TransportException.Offline(
                "Компьютер не найден в домашней сети",
                err,
            )
            else -> err
        }
    }

    private fun mapPairHttpError(code: Int, rawBody: String): TransportException {
        val parsed = runCatching { json.decodeFromString(DirectApiErrorBody.serializer(), rawBody) }.getOrNull()
        val apiCode = parsed?.code.orEmpty()
        val msg = parsed?.error?.ifBlank { null } ?: "HTTP $code"
        return when {
            code == 429 || apiCode == "rate_limited" -> TransportException.RateLimited(message = "Слишком много попыток, подождите минуту")
            apiCode == "pair_regenerated" -> TransportException.Unauthorized("Превышено число попыток — код на компьютере обновлён")
            code == 401 -> TransportException.Unauthorized("Неверный или просроченный код подключения")
            else -> mapHttpError(code, rawBody)
        }
    }

    private fun mapHttpError(code: Int, rawBody: String): TransportException {
        val parsed = runCatching { json.decodeFromString(DirectApiErrorBody.serializer(), rawBody) }.getOrNull()
        val msg = parsed?.error?.ifBlank { null } ?: "HTTP $code"
        return when (code) {
            400 -> TransportException.InvalidPath(msg)
            401 -> TransportException.Unauthorized(msg)
            403 -> TransportException.Forbidden(msg)
            404 -> TransportException.NotFound(msg)
            409 -> TransportException.Conflict(msg)
            429 -> TransportException.RateLimited(message = msg)
            507 -> TransportException.QuotaExceeded(msg)
            else -> TransportException.Offline("Ошибка сервера ($code): $msg")
        }
    }

    private fun requireConfig(): DirectConnectionConfig {
        val cfg = configProvider()
        if (cfg == null || !cfg.isConfigured) {
            throw TransportException.Unauthorized("Прямая связь с компьютером не настроена")
        }
        return cfg
    }

    private fun readStreamText(stream: InputStream?): String {
        if (stream == null) return ""
        return stream.use { it.readBytes().toString(StandardCharsets.UTF_8) }
    }

    private fun encodeQuery(raw: String): String =
        URLEncoder.encode(raw, StandardCharsets.UTF_8.name()).replace("+", "%20")

    private fun DirectRemoteFileDto.toRemoteFile(): RemoteFile = RemoteFile(
        path = path,
        name = name,
        size = size,
        md5 = md5,
        sha256 = sha256,
        modTimeMs = modTimeMs,
        etag = etag,
        isDir = isDir,
    )

    companion object {
        const val API_PREFIX = "/api/sync/v1"
        private const val REDISCOVERY_COOLDOWN_MS = 10_000L

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
        }

        fun loadConfig(store: SyncCredentialStore): DirectConnectionConfig? {
            val raw = store.getSecret(SyncProfileStore.TRANSPORT_DIRECT) ?: return null
            return runCatching {
                defaultJson.decodeFromString(DirectConnectionConfig.serializer(), raw)
            }.getOrNull()
        }

        fun saveConfig(store: SyncCredentialStore, config: DirectConnectionConfig) {
            val raw = defaultJson.encodeToString(DirectConnectionConfig.serializer(), config)
            store.setSecret(SyncProfileStore.TRANSPORT_DIRECT, raw)
        }
    }
}
