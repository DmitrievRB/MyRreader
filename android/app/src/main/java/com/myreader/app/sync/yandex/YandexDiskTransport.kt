package com.myreader.app.sync.yandex

import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportCapabilities
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.TransportQuota
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.time.OffsetDateTime
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * Zero-dependency Yandex Disk REST API (`app:/`) implementation of [SyncTransport]
 * built on [HttpURLConnection], `kotlinx.serialization.json`, and coroutines.
 */
class YandexDiskTransport(
    private val tokens: YandexTokenSource,
    private val apiBaseUrl: String = DEFAULT_API_BASE_URL,
    private val operationPollIntervalMs: Long = DEFAULT_OPERATION_POLL_INTERVAL_MS,
    private val pageSize: Int = DEFAULT_PAGE_SIZE,
    private val json: Json = YandexAuthManager.defaultJson,
) : SyncTransport {

    override val id: String = SyncProfileStore.TRANSPORT_YANDEX
    override val displayName: String = "Яндекс Диск"
    override val capabilities: TransportCapabilities = TransportCapabilities(
        contentMd5 = true,
        contentSha256 = true,
        quota = true,
        conditionalWrite = false,
        nativeMove = true,
    )

    override suspend fun ping(): TransportQuota = withContext(Dispatchers.IO) {
        val resp = doAuthorized("GET", buildApiUrl("", emptyMap()))
        if (resp.code == 403) {
            statDiskPath("")
            return@withContext TransportQuota(known = false)
        }
        if (resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
        }
        val info = runCatching { json.decodeFromString(YandexDiskInfo.serializer(), resp.body) }
            .getOrElse { throw IllegalStateException("yandex: invalid disk info json", it) }
        if (info.totalSpace <= 0L && info.usedSpace < 0L) {
            TransportQuota(known = false)
        } else {
            TransportQuota(usedBytes = info.usedSpace, totalBytes = info.totalSpace, known = true)
        }
    }

    override suspend fun ensureDir(relDir: String): Unit = withContext(Dispatchers.IO) {
        if (relDir.isEmpty()) return@withContext
        val cleaned = TransportPath.cleanRelPath(relDir)
        val segments = cleaned.split('/')
        var current = ""
        for (seg in segments) {
            current = if (current.isEmpty()) seg else "$current/$seg"
            val url = buildApiUrl("/resources", mapOf("path" to "$APP_ROOT_PREFIX$current"))
            val resp = doAuthorized("PUT", url)
            if (resp.code == 201 || resp.code == 200) continue
            if (resp.code == 409) {
                val apiErr = parseApiError(resp.body)
                if (apiErr.error == "DiskPathPointsToExistentDirectoryError") continue
                val existing = runCatching { statDiskPath(current) }.getOrNull()
                if (existing?.isDir == true) continue
            }
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
        }
    }

    override suspend fun list(relDir: String): List<RemoteFile> = withContext(Dispatchers.IO) {
        val (diskPath, cleaned) = toDiskDir(relDir)
        val out = mutableListOf<RemoteFile>()
        val limit = if (pageSize > 0) pageSize else DEFAULT_PAGE_SIZE
        var offset = 0
        while (true) {
            val url = buildApiUrl(
                "/resources",
                mapOf(
                    "path" to diskPath,
                    "limit" to limit.toString(),
                    "offset" to offset.toString(),
                ),
            )
            val resp = doAuthorized("GET", url)
            if (resp.code !in 200..299) {
                throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
            }
            val resource = json.decodeFromString(YandexResource.serializer(), resp.body)
            val embedded = resource.embedded ?: break
            if (embedded.items.isEmpty()) break
            for (child in embedded.items) {
                out.add(toRemoteFile(cleaned, child))
            }
            offset += embedded.items.size
            if (embedded.total > 0 && offset >= embedded.total) break
            if (embedded.items.size < limit && embedded.total == 0) break
        }
        out
    }

    override suspend fun stat(relPath: String): RemoteFile = withContext(Dispatchers.IO) {
        val cleaned = TransportPath.cleanRelPath(relPath)
        statDiskPath(cleaned)
    }

    private suspend fun statDiskPath(cleanedOrEmpty: String): RemoteFile {
        val diskPath = if (cleanedOrEmpty.isEmpty()) APP_ROOT_PREFIX else "$APP_ROOT_PREFIX$cleanedOrEmpty"
        val url = buildApiUrl("/resources", mapOf("path" to diskPath, "limit" to "0"))
        val resp = doAuthorized("GET", url)
        if (resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
        }
        val item = json.decodeFromString(YandexResource.serializer(), resp.body)
        val parent = if (cleanedOrEmpty.isEmpty()) "" else TransportPath.splitDirBase(cleanedOrEmpty).first
        return toRemoteFile(parent, item)
    }

    override suspend fun <T> open(
        relPath: String,
        reader: suspend (InputStream, RemoteFile) -> T,
    ): T {
        val cleaned = TransportPath.cleanRelPath(relPath)
        val meta = withContext(Dispatchers.IO) { statDiskPath(cleaned) }
        val href = withContext(Dispatchers.IO) {
            val url = buildApiUrl("/resources/download", mapOf("path" to "$APP_ROOT_PREFIX$cleaned"))
            val resp = doAuthorized("GET", url)
            if (resp.code !in 200..299) {
                throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
            }
            val link = json.decodeFromString(YandexLink.serializer(), resp.body)
            if (link.href.isBlank()) throw IllegalStateException("yandex: empty download href for $relPath")
            link.href
        }

        var conn: HttpURLConnection? = null
        var stream: InputStream? = null
        try {
            // Do NOT send Authorization header to storage download href hosts.
            conn = withContext(Dispatchers.IO) {
                try {
                    val c = (URL(href).openConnection() as HttpURLConnection).apply {
                        requestMethod = "GET"
                        connectTimeout = 20_000
                        readTimeout = 60_000
                        instanceFollowRedirects = true
                    }
                    val code = c.responseCode
                    if (code !in 200..299) {
                        val errBody = c.errorStream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
                        val retry = c.getHeaderField("Retry-After")
                        c.disconnect()
                        throw mapHttpError(code, retry, errBody)
                    }
                    c
                } catch (ce: CancellationException) {
                    throw ce
                } catch (te: TransportException) {
                    throw te
                } catch (ioe: IOException) {
                    throw TransportException.Offline("yandex download: ${ioe.message}", ioe)
                }
            }
            stream = conn.inputStream
            return reader(stream, meta)
        } finally {
            runCatching { stream?.close() }
            runCatching { conn?.disconnect() }
        }
    }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile = withContext(Dispatchers.IO) {
        val cleaned = TransportPath.cleanRelPath(relPath)
        require(size >= 0L) { "yandex: invalid size $size for $relPath" }

        val (parent, _) = TransportPath.splitDirBase(cleaned)
        if (parent.isNotEmpty()) {
            ensureDir(parent)
        }

        // Always request a fresh upload href on every attempt (safe with RetryingTransport).
        val linkResp = doAuthorized(
            "GET",
            buildApiUrl("/resources/upload", mapOf("path" to "$APP_ROOT_PREFIX$cleaned", "overwrite" to "true")),
        )
        if (linkResp.code !in 200..299) {
            throw mapHttpError(linkResp.code, linkResp.retryAfterRaw, linkResp.body)
        }
        val link = json.decodeFromString(YandexLink.serializer(), linkResp.body)
        if (link.href.isBlank()) throw IllegalStateException("yandex: empty upload href for $relPath")

        var conn: HttpURLConnection? = null
        try {
            // Do NOT send Authorization header to storage upload href hosts.
            conn = (URL(link.href).openConnection() as HttpURLConnection).apply {
                requestMethod = "PUT"
                connectTimeout = 20_000
                readTimeout = 300_000
                doOutput = true
                instanceFollowRedirects = true
                setFixedLengthStreamingMode(size)
            }
            bodyProvider().use { input ->
                conn.outputStream.use { out ->
                    if (size > 0L) {
                        val buf = ByteArray(16 * 1024)
                        while (true) {
                            val read = input.read(buf)
                            if (read < 0) break
                            out.write(buf, 0, read)
                        }
                    }
                    out.flush()
                }
            }
            val code = conn.responseCode
            val respStream = if (code in 200..299) conn.inputStream else conn.errorStream
            val body = respStream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
            if (code !in 200..299) {
                throw mapHttpError(code, conn.getHeaderField("Retry-After"), body)
            }
        } catch (ce: CancellationException) {
            throw ce
        } catch (te: TransportException) {
            throw te
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex upload: ${ioe.message}", ioe)
        } finally {
            conn?.disconnect()
        }

        statDiskPath(cleaned)
    }

    override suspend fun move(srcPath: String, dstPath: String): Unit = withContext(Dispatchers.IO) {
        val fromClean = TransportPath.cleanRelPath(srcPath)
        val toClean = TransportPath.cleanRelPath(dstPath)
        if (TransportPath.pathKey(fromClean) == TransportPath.pathKey(toClean)) {
            statDiskPath(fromClean)
            return@withContext
        }
        val (dstParent, _) = TransportPath.splitDirBase(toClean)
        if (dstParent.isNotEmpty()) {
            ensureDir(dstParent)
        }
        val url = buildApiUrl(
            "/resources/move",
            mapOf(
                "from" to "$APP_ROOT_PREFIX$fromClean",
                "path" to "$APP_ROOT_PREFIX$toClean",
                "overwrite" to "true",
            ),
        )
        val resp = doAuthorized("POST", url)
        if (resp.code == 202) {
            val link = json.decodeFromString(YandexLink.serializer(), resp.body)
            waitOperation(link.href)
            return@withContext
        }
        if (resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
        }
    }

    override suspend fun delete(relPath: String): Unit = withContext(Dispatchers.IO) {
        val cleaned = TransportPath.cleanRelPath(relPath)
        val url = buildApiUrl(
            "/resources",
            mapOf(
                "path" to "$APP_ROOT_PREFIX$cleaned",
                "permanently" to "true",
            ),
        )
        val resp = doAuthorized("DELETE", url)
        if (resp.code == 404 || resp.code == 204) return@withContext
        if (resp.code == 202) {
            val link = json.decodeFromString(YandexLink.serializer(), resp.body)
            waitOperation(link.href)
            return@withContext
        }
        if (resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
        }
    }

    private suspend fun waitOperation(href: String) {
        val trimmed = href.trim()
        if (trimmed.isEmpty()) throw IllegalStateException("yandex: 202 response missing operation href")
        val target = if (trimmed.startsWith("/")) {
            val base = URL(apiBaseUrl)
            "${base.protocol}://${base.authority}$trimmed"
        } else {
            trimmed
        }

        var delayMs = if (operationPollIntervalMs > 0L) operationPollIntervalMs else DEFAULT_OPERATION_POLL_INTERVAL_MS
        while (true) {
            val resp = doAuthorized("GET", target)
            if (resp.code !in 200..299) {
                throw mapHttpError(resp.code, resp.retryAfterRaw, resp.body)
            }
            val op = json.decodeFromString(YandexOperation.serializer(), resp.body)
            when (op.status) {
                "success" -> return
                "failed" -> throw IllegalStateException("yandex: async operation failed")
                "in-progress" -> Unit
                else -> throw IllegalStateException("yandex: unknown async operation status '${op.status}'")
            }
            delay(delayMs)
            delayMs = (delayMs * 2).coerceAtMost(MAX_OPERATION_POLL_INTERVAL_MS)
        }
    }

    private data class HttpResult(val code: Int, val body: String, val retryAfterRaw: String?)

    private suspend fun doAuthorized(method: String, urlString: String): HttpResult {
        val token = tokens.accessToken()
        val first = doOnce(method, urlString, token)
        if (first.code != 401) return first

        // Exactly one refresh attempt on HTTP 401.
        val refreshed = tokens.refresh()
        if (refreshed.accessToken.isBlank()) {
            throw TransportException.Unauthorized("yandex: refresh returned empty token")
        }
        return doOnce(method, urlString, refreshed.accessToken)
    }

    private fun doOnce(method: String, urlString: String, accessToken: String): HttpResult {
        var conn: HttpURLConnection? = null
        return try {
            conn = (URL(urlString).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = 20_000
                readTimeout = 45_000
                setRequestProperty("Accept", "application/json")
                if (accessToken.isNotBlank()) {
                    setRequestProperty("Authorization", "OAuth $accessToken")
                }
                if (method == "PUT" || method == "POST") {
                    doOutput = false
                }
            }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
            HttpResult(code = code, body = body, retryAfterRaw = conn.getHeaderField("Retry-After"))
        } catch (ce: CancellationException) {
            throw ce
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex $method: ${ioe.message}", ioe)
        } finally {
            conn?.disconnect()
        }
    }

    private fun toDiskDir(relDir: String): Pair<String, String> {
        if (relDir.isEmpty()) return APP_ROOT_PREFIX to ""
        val cleaned = TransportPath.cleanRelDir(relDir)
        return if (cleaned.isEmpty()) APP_ROOT_PREFIX to "" else "$APP_ROOT_PREFIX$cleaned" to cleaned
    }

    private fun buildApiUrl(endpoint: String, params: Map<String, String>): String {
        val base = "${apiBaseUrl.trimEnd('/')}$endpoint"
        if (params.isEmpty()) return base
        val qs = params.entries.joinToString("&") { (k, v) ->
            "${URLEncoder.encode(k, StandardCharsets.UTF_8.name())}=${URLEncoder.encode(v, StandardCharsets.UTF_8.name())}"
        }
        return "$base?$qs"
    }

    private fun toRemoteFile(baseDir: String, item: YandexResource): RemoteFile {
        val name = item.name.ifBlank {
            item.path.removePrefix(APP_ROOT_PREFIX).substringAfterLast('/').takeIf { it != "." } ?: ""
        }
        val relPath = when {
            item.path.startsWith(APP_ROOT_PREFIX) -> item.path.removePrefix(APP_ROOT_PREFIX).trim('/')
            baseDir.isEmpty() -> name
            name.isEmpty() -> baseDir
            else -> "$baseDir/$name"
        }
        val modMs = parseModTimeMs(item.modified)
        val etag = if (item.revision != 0L) item.revision.toString() else ""
        return RemoteFile(
            path = relPath,
            name = name,
            size = item.size ?: 0L,
            md5 = item.md5.trim().lowercase(Locale.ROOT),
            sha256 = item.sha256.trim().lowercase(Locale.ROOT),
            modTimeMs = modMs,
            etag = etag,
            isDir = item.type == "dir",
        )
    }

    private fun parseModTimeMs(raw: String): Long {
        if (raw.isBlank()) return 0L
        return runCatching { OffsetDateTime.parse(raw, DateTimeFormatter.ISO_OFFSET_DATE_TIME).toInstant().toEpochMilli() }
            .recoverCatching { ZonedDateTime.parse(raw).toInstant().toEpochMilli() }
            .getOrDefault(0L)
    }

    private fun parseApiError(body: String): YandexApiError {
        if (body.isBlank()) return YandexApiError()
        return runCatching { json.decodeFromString(YandexApiError.serializer(), body) }
            .getOrDefault(YandexApiError())
    }

    private fun mapHttpError(code: Int, retryAfterRaw: String?, body: String): Exception {
        val apiErr = parseApiError(body)
        val detail = buildString {
            append("yandex HTTP ").append(code)
            if (apiErr.error.isNotBlank()) append(" (").append(apiErr.error).append(")")
            when {
                apiErr.message.isNotBlank() -> append(": ").append(apiErr.message)
                apiErr.description.isNotBlank() -> append(": ").append(apiErr.description)
            }
        }
        if (code == 507 || apiErr.error == "DiskStorageQuotaExhaustedError") {
            return TransportException.QuotaExceeded(detail)
        }
        return when (code) {
            401 -> TransportException.Unauthorized(detail)
            403 -> TransportException.Forbidden(detail)
            404 -> TransportException.NotFound(detail)
            409 -> TransportException.Conflict(detail)
            423, 429 -> TransportException.RateLimited(retryAfterMs = parseRetryAfterMs(retryAfterRaw), message = detail)
            in 500..599 -> TransportException.Offline(detail)
            else -> IllegalStateException(detail)
        }
    }

    private fun parseRetryAfterMs(raw: String?): Long? {
        val s = raw?.trim().orEmpty()
        if (s.isEmpty()) return null
        val secs = s.toLongOrNull()
        if (secs != null && secs > 0L) return secs * 1_000L
        return runCatching {
            val target = ZonedDateTime.parse(s, DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli()
            val diff = target - System.currentTimeMillis()
            if (diff > 0L) diff else null
        }.getOrNull()
    }

    companion object {
        const val DEFAULT_API_BASE_URL = "https://cloud-api.yandex.net/v1/disk"
        const val APP_ROOT_PREFIX = "app:/"
        const val DEFAULT_OPERATION_POLL_INTERVAL_MS = 250L
        const val MAX_OPERATION_POLL_INTERVAL_MS = 2_000L
        const val DEFAULT_PAGE_SIZE = 100
    }
}
