package com.myreader.app.sync.yandex

import com.myreader.app.sync.SyncCredentialStore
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
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import org.w3c.dom.Element
import org.w3c.dom.Node
import java.io.BufferedInputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.FilterInputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URI
import java.net.URL
import java.net.URLDecoder
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.text.Normalizer
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.util.Base64
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import javax.net.ssl.SSLParameters
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.xml.parsers.DocumentBuilderFactory

@Serializable
data class YandexWebDavCredentials(
    val login: String,
    val appPassword: String,
    val baseUrl: String = YandexWebDavTransport.DEFAULT_BASE_URL,
    val rootPath: String = YandexWebDavTransport.DEFAULT_ROOT_PATH,
)

class YandexWebDavCredentialStore(
    private val credentialStore: SyncCredentialStore,
    private val secretKey: String = SyncProfileStore.TRANSPORT_YANDEX_WEBDAV,
    private val json: Json = SyncCredentialStore.defaultJson,
) {
    fun save(login: String, appPassword: String): YandexWebDavCredentials {
        val cleanLogin = login.trim()
        val cleanPass = appPassword.trim()
        require(cleanLogin.isNotEmpty() && cleanPass.isNotEmpty()) {
            "Укажите логин и пароль приложения Яндекс Диска"
        }
        val creds = YandexWebDavCredentials(
            login = cleanLogin,
            appPassword = cleanPass,
        )
        val encoded = json.encodeToString(YandexWebDavCredentials.serializer(), creds)
        credentialStore.setSecret(secretKey, encoded)
        return creds
    }

    fun load(): YandexWebDavCredentials? {
        val raw = credentialStore.getSecret(secretKey) ?: return null
        val creds = runCatching {
            json.decodeFromString(YandexWebDavCredentials.serializer(), raw)
        }.getOrNull() ?: return null
        if (creds.login.isBlank() || creds.appPassword.isBlank()) return null
        return creds
    }

    fun isConfigured(): Boolean = load() != null

    fun clear() {
        credentialStore.deleteSecret(secretKey)
    }
}

fun interface YandexWebDavCredentialsProvider {
    fun credentials(): YandexWebDavCredentials?
}

/**
 * Zero-dependency Yandex Disk WebDAV fallback adapter (`https://webdav.yandex.ru`, Basic Auth
 * with application password). Performs atomic uploads (`PUT <path>.tmp` -> `MOVE` with
 * `Overwrite: T`), `PROPFIND` directory listings, and maintains a local hash cache keyed by
 * `(pathKey, size, etag, modTimeMs)`.
 */
class YandexWebDavTransport(
    private val credentialsProvider: YandexWebDavCredentialsProvider,
    baseUrl: String = DEFAULT_BASE_URL,
    rootPath: String = DEFAULT_ROOT_PATH,
) : SyncTransport {

    private val defaultBaseUrl: String = baseUrl.trim().trimEnd('/').ifEmpty { DEFAULT_BASE_URL }
    private val rootPrefix: String = normalizeRootPrefix(rootPath)
    private val ensuredDirs = ConcurrentHashMap.newKeySet<String>()
    private val hashCache = ConcurrentHashMap<HashCacheKey, HashCacheVal>()
    private val hashHits = AtomicLong(0L)

    override val id: String = SyncProfileStore.TRANSPORT_YANDEX_WEBDAV
    override val displayName: String = "Яндекс Диск (пароль приложения)"
    override val capabilities: TransportCapabilities = TransportCapabilities(
        contentMd5 = false,
        contentSha256 = false,
        quota = true,
        conditionalWrite = false,
        nativeMove = true,
    )

    fun hashCacheHits(): Long = hashHits.get()

    override suspend fun ping(): TransportQuota = withContext(Dispatchers.IO) {
        val body = """<?xml version="1.0" encoding="utf-8"?>
<D:propfind xmlns:D="DAV:">
  <D:prop>
    <D:quota-available-bytes/>
    <D:quota-used-bytes/>
    <D:resourcetype/>
  </D:prop>
</D:propfind>"""
        val resp = doWebDavMethod(
            method = "PROPFIND",
            davPath = "/",
            headers = mapOf(
                "Depth" to "0",
                "Content-Type" to "application/xml; charset=utf-8",
            ),
            body = body.toByteArray(StandardCharsets.UTF_8),
        )
        if (resp.code != 207 && resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.bodyText())
        }
        val entries = parseMultiStatus(resp.body)
        for (entry in entries) {
            val used = entry.quotaUsedBytes
            val avail = entry.quotaAvailableBytes
            if (used != null && avail != null && used >= 0L && avail >= 0L) {
                return@withContext TransportQuota(
                    usedBytes = used,
                    totalBytes = used + avail,
                    known = true,
                )
            }
        }
        TransportQuota(known = false)
    }

    override suspend fun ensureDir(relDir: String): Unit = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelDir(relDir)
        val segs = mutableListOf<String>()
        if (rootPrefix.isNotEmpty()) {
            segs.addAll(rootPrefix.trim('/').split('/').filter { it.isNotEmpty() })
        }
        if (clean.isNotEmpty()) {
            segs.addAll(clean.split('/').filter { it.isNotEmpty() })
        }
        if (segs.isEmpty()) return@withContext

        var current = ""
        for (seg in segs) {
            current += "/$seg"
            if (ensuredDirs.contains(current)) {
                continue
            }
            val resp = doWebDavMethod(
                method = "MKCOL",
                davPath = "$current/",
                headers = emptyMap(),
                body = null,
            )
            when (resp.code) {
                200, 201, 204, 405 -> {
                    ensuredDirs.add(current)
                    continue
                }
                409 -> {
                    val existing = runCatching { statDavPath(current, "") }.getOrNull()
                    if (existing?.isDir == true) {
                        ensuredDirs.add(current)
                        continue
                    }
                    throw mapHttpError(resp.code, resp.retryAfterRaw, resp.bodyText())
                }
                else -> throw mapHttpError(resp.code, resp.retryAfterRaw, resp.bodyText())
            }
        }
    }

    override suspend fun list(relDir: String): List<RemoteFile> = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelDir(relDir)
        val rawDav = toWebDavPath(clean)
        val davPath = if (rawDav.endsWith("/")) rawDav else "$rawDav/"
        val entries = propfind(davPath, "1")
        val targetNorm = decodeHrefPath(davPath).trimEnd('/').ifEmpty { "/" }

        val dedup = linkedMapOf<String, RemoteFile>()
        for (entry in entries) {
            val decoded = decodeHrefPath(entry.href)
            val cmp = decoded.trimEnd('/').ifEmpty { "/" }
            if (cmp == targetNorm) continue

            val rel = stripRootPrefix(decoded) ?: run {
                val baseName = Normalizer.normalize(
                    entry.displayName.ifBlank { cmp.substringAfterLast('/') },
                    Normalizer.Form.NFC,
                )
                if (baseName.isBlank()) "" else if (clean.isEmpty()) baseName else "$clean/$baseName"
            }
            if (rel.isEmpty()) continue
            val cleanRel = runCatching { TransportPath.cleanRelPath(rel) }.getOrNull() ?: continue
            val name = TransportPath.splitDirBase(cleanRel).second
            if (isTempWebDavName(name)) continue

            val rf = enrichFromHashCache(
                RemoteFile(
                    path = cleanRel,
                    name = name,
                    size = if (entry.isDir) 0L else entry.contentLength.coerceAtLeast(0L),
                    modTimeMs = entry.lastModifiedMs,
                    etag = entry.etag,
                    isDir = entry.isDir,
                ),
            )
            val key = TransportPath.pathKey(cleanRel)
            val prev = dedup[key]
            if (prev == null || rf.modTimeMs > prev.modTimeMs) {
                dedup[key] = rf
            }
        }
        dedup.values.sortedBy { TransportPath.pathKey(it.path) }
    }

    override suspend fun stat(relPath: String): RemoteFile = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        statDavPath(toWebDavPath(clean), clean)
    }

    private fun statDavPath(davPath: String, relPath: String): RemoteFile {
        val entries = propfind(davPath, "0")
        val first = entries.firstOrNull() ?: throw TransportException.NotFound("yandex_webdav: not found $relPath")
        val clean = relPath.ifEmpty {
            stripRootPrefix(decodeHrefPath(first.href)).orEmpty()
        }
        val name = if (clean.isEmpty()) "" else TransportPath.splitDirBase(clean).second
        return enrichFromHashCache(
            RemoteFile(
                path = Normalizer.normalize(clean, Normalizer.Form.NFC),
                name = Normalizer.normalize(name, Normalizer.Form.NFC),
                size = if (first.isDir) 0L else first.contentLength.coerceAtLeast(0L),
                modTimeMs = first.lastModifiedMs,
                etag = first.etag,
                isDir = first.isDir,
            ),
        )
    }

    override suspend fun <T> open(
        relPath: String,
        reader: suspend (InputStream, RemoteFile) -> T,
    ): T {
        val clean = TransportPath.cleanRelPath(relPath)
        val meta = withContext(Dispatchers.IO) { statDavPath(toWebDavPath(clean), clean) }
        val (base, authHeader) = requireConfig()
        val url = joinWebDavUrl(base, toWebDavPath(clean))

        var conn: HttpURLConnection? = null
        var rawStream: InputStream? = null
        try {
            conn = withContext(Dispatchers.IO) {
                try {
                    val c = (URL(url).openConnection() as HttpURLConnection).apply {
                        requestMethod = "GET"
                        connectTimeout = 20_000
                        readTimeout = 60_000
                        instanceFollowRedirects = false
                        setRequestProperty("Authorization", authHeader)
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
                    throw TransportException.Offline("yandex_webdav download: ${ioe.message}", ioe)
                }
            }
            val md5 = MessageDigest.getInstance("MD5")
            val sha256 = MessageDigest.getInstance("SHA-256")
            rawStream = HashCachingInputStream(
                input = conn.inputStream,
                md5 = md5,
                sha256 = sha256,
                expectedSize = meta.size,
            ) { md5Hex, shaHex ->
                storeHashCache(meta, md5Hex, shaHex)
            }
            return reader(rawStream, meta)
        } finally {
            runCatching { rawStream?.close() }
            runCatching { conn?.disconnect() }
        }
    }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        require(size >= 0L) { "yandex_webdav: invalid size $size for $relPath" }

        val (parent, _) = TransportPath.splitDirBase(clean)
        if (parent.isNotEmpty()) {
            ensureDir(parent)
        } else if (rootPrefix.isNotEmpty()) {
            ensureDir("")
        }

        val (base, authHeader) = requireConfig()
        val dstDavPath = toWebDavPath(clean)
        val tmpDavPath = "$dstDavPath.tmp"
        val tmpUrl = joinWebDavUrl(base, tmpDavPath)

        val md5 = MessageDigest.getInstance("MD5")
        val sha256 = MessageDigest.getInstance("SHA-256")
        var conn: HttpURLConnection? = null
        try {
            conn = (URL(tmpUrl).openConnection() as HttpURLConnection).apply {
                requestMethod = "PUT"
                connectTimeout = 20_000
                readTimeout = 300_000
                doOutput = true
                instanceFollowRedirects = false
                setRequestProperty("Authorization", authHeader)
                setRequestProperty("Content-Type", "application/octet-stream")
                setFixedLengthStreamingMode(size)
            }
            bodyProvider().use { input ->
                conn.outputStream.use { out ->
                    if (size > 0L) {
                        val buf = ByteArray(16 * 1024)
                        while (true) {
                            val read = input.read(buf)
                            if (read < 0) break
                            md5.update(buf, 0, read)
                            sha256.update(buf, 0, read)
                            out.write(buf, 0, read)
                        }
                    }
                    out.flush()
                }
            }
            val code = conn.responseCode
            val respStream = when {
                code == 204 -> null
                code in 200..299 -> conn.inputStream
                else -> conn.errorStream
            }
            val respBody = respStream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
            if (code !in 200..299) {
                if (code == 404 || code == 409) {
                    ensuredDirs.clear()
                }
                throw mapHttpError(code, conn.getHeaderField("Retry-After"), respBody)
            }
        } catch (ce: CancellationException) {
            throw ce
        } catch (te: TransportException) {
            throw te
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex_webdav upload: ${ioe.message}", ioe)
        } finally {
            conn?.disconnect()
        }

        try {
            moveRaw(tmpDavPath, dstDavPath)
        } catch (e: Throwable) {
            runCatching { deleteRaw(tmpDavPath) }
            throw e
        }

        val meta = statDavPath(dstDavPath, clean)
        val md5Hex = toHex(md5.digest())
        val shaHex = toHex(sha256.digest())
        storeHashCache(meta, md5Hex, shaHex)
        meta.copy(md5 = md5Hex, sha256 = shaHex)
    }

    override suspend fun move(srcPath: String, dstPath: String): Unit = withContext(Dispatchers.IO) {
        val fromClean = TransportPath.cleanRelPath(srcPath)
        val toClean = TransportPath.cleanRelPath(dstPath)
        if (TransportPath.pathKey(fromClean) == TransportPath.pathKey(toClean)) {
            statDavPath(toWebDavPath(fromClean), fromClean)
            return@withContext
        }
        val (dstParent, _) = TransportPath.splitDirBase(toClean)
        if (dstParent.isNotEmpty()) {
            ensureDir(dstParent)
        } else if (rootPrefix.isNotEmpty()) {
            ensureDir("")
        }
        moveRaw(toWebDavPath(fromClean), toWebDavPath(toClean))
    }

    override suspend fun delete(relPath: String): Unit = withContext(Dispatchers.IO) {
        val clean = TransportPath.cleanRelPath(relPath)
        deleteRaw(toWebDavPath(clean))
    }

    private fun moveRaw(srcDavPath: String, dstDavPath: String) {
        val (base, _) = requireConfig()
        val dstUrl = joinWebDavUrl(base, dstDavPath)
        val resp = doWebDavMethod(
            method = "MOVE",
            davPath = srcDavPath,
            headers = mapOf(
                "Destination" to dstUrl,
                "Overwrite" to "T",
            ),
            body = null,
        )
        if (resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.bodyText())
        }
    }

    private fun deleteRaw(davPath: String) {
        val (base, authHeader) = requireConfig()
        val targetUrl = joinWebDavUrl(base, davPath)
        var conn: HttpURLConnection? = null
        try {
            conn = (URL(targetUrl).openConnection() as HttpURLConnection).apply {
                requestMethod = "DELETE"
                connectTimeout = 20_000
                readTimeout = 30_000
                instanceFollowRedirects = false
                setRequestProperty("Authorization", authHeader)
            }
            val code = conn.responseCode
            if (code == 404) {
                runCatching { conn.errorStream?.close() }
                return
            }
            if (code == 204) {
                return
            }
            if (code in 200..299) {
                runCatching { conn.inputStream?.close() }
                return
            }
            val errBody = conn.errorStream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
            throw mapHttpError(code, conn.getHeaderField("Retry-After"), errBody)
        } catch (te: TransportException) {
            throw te
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex_webdav DELETE: ${ioe.message}", ioe)
        } finally {
            conn?.disconnect()
        }
    }

    private fun propfind(davPath: String, depth: String): List<DavEntry> {
        val body = """<?xml version="1.0" encoding="utf-8"?>
<D:propfind xmlns:D="DAV:">
  <D:prop>
    <D:resourcetype/>
    <D:getcontentlength/>
    <D:getlastmodified/>
    <D:getetag/>
    <D:displayname/>
  </D:prop>
</D:propfind>"""
        val resp = doWebDavMethod(
            method = "PROPFIND",
            davPath = davPath,
            headers = mapOf(
                "Depth" to depth,
                "Content-Type" to "application/xml; charset=utf-8",
            ),
            body = body.toByteArray(StandardCharsets.UTF_8),
        )
        if (resp.code != 207 && resp.code !in 200..299) {
            throw mapHttpError(resp.code, resp.retryAfterRaw, resp.bodyText())
        }
        return parseMultiStatus(resp.body)
    }

    private fun requireConfig(): Pair<String, String> {
        val creds = credentialsProvider.credentials()
            ?: throw TransportException.Unauthorized("yandex_webdav: не заданы логин и пароль приложения")
        val login = creds.login.trim()
        val pass = creds.appPassword.trim()
        if (login.isEmpty() || pass.isEmpty()) {
            throw TransportException.Unauthorized("yandex_webdav: не заданы логин и пароль приложения")
        }
        val base = creds.baseUrl.trim().trimEnd('/').ifEmpty { defaultBaseUrl }
        val token = Base64.getEncoder().encodeToString("$login:$pass".toByteArray(StandardCharsets.UTF_8))
        return base to "Basic $token"
    }

    /**
     * Executes custom WebDAV HTTP methods (`PROPFIND`, `MKCOL`, `MOVE`) over pure [Socket]/[SSLSocket]
     * because [HttpURLConnection] rejects non-standard HTTP method names on both Android and JDK 17.
     */
    private fun doWebDavMethod(
        method: String,
        davPath: String,
        headers: Map<String, String>,
        body: ByteArray?,
    ): RawHttpResponse {
        val (base, authHeader) = requireConfig()
        val targetUri = URI(joinWebDavUrl(base, davPath))
        val isHttps = targetUri.scheme.equals("https", ignoreCase = true)
        val host = targetUri.host ?: throw IllegalArgumentException("yandex_webdav: missing host in $base")
        val port = if (targetUri.port > 0) targetUri.port else if (isHttps) 443 else 80
        val rawRequestPath = buildString {
            append(targetUri.rawPath.ifEmpty { "/" })
            if (!targetUri.rawQuery.isNullOrEmpty()) {
                append('?').append(targetUri.rawQuery)
            }
        }
        val hostHeader = if ((isHttps && port == 443) || (!isHttps && port == 80)) host else "$host:$port"

        var socket: Socket? = null
        try {
            socket = if (isHttps) {
                val baseSock = Socket()
                baseSock.connect(InetSocketAddress(host, port), 20_000)
                baseSock.soTimeout = 60_000
                val sslSock = (SSLSocketFactory.getDefault() as SSLSocketFactory)
                    .createSocket(baseSock, host, port, true) as SSLSocket
                val params = sslSock.sslParameters ?: SSLParameters()
                params.endpointIdentificationAlgorithm = "HTTPS"
                sslSock.sslParameters = params
                sslSock.startHandshake()
                sslSock
            } else {
                Socket().apply {
                    connect(InetSocketAddress(host, port), 20_000)
                    soTimeout = 60_000
                }
            }

            val reqHead = buildString {
                append(method).append(' ').append(rawRequestPath).append(" HTTP/1.1\r\n")
                append("Host: ").append(hostHeader).append("\r\n")
                append("Authorization: ").append(authHeader).append("\r\n")
                append("Connection: close\r\n")
                for ((k, v) in headers) {
                    append(k).append(": ").append(v).append("\r\n")
                }
                if (body != null) {
                    append("Content-Length: ").append(body.size).append("\r\n")
                }
                append("\r\n")
            }.toByteArray(StandardCharsets.US_ASCII)

            val out = socket.getOutputStream()
            out.write(reqHead)
            if (body != null && body.isNotEmpty()) {
                out.write(body)
            }
            out.flush()

            val input = BufferedInputStream(socket.getInputStream(), 16 * 1024)
            val statusLine = readAsciiLine(input)
                ?: throw TransportException.Offline("yandex_webdav $method: empty HTTP response")
            val statusParts = statusLine.split(' ', limit = 3)
            val statusCode = statusParts.getOrNull(1)?.toIntOrNull()
                ?: throw TransportException.Offline("yandex_webdav $method: malformed status line '$statusLine'")

            val respHeaders = linkedMapOf<String, String>()
            while (true) {
                val line = readAsciiLine(input) ?: break
                if (line.isEmpty()) break
                val colon = line.indexOf(':')
                if (colon > 0) {
                    val key = line.substring(0, colon).trim().lowercase(Locale.ROOT)
                    val value = line.substring(colon + 1).trim()
                    respHeaders[key] = value
                }
            }

            val isChunked = respHeaders["transfer-encoding"]?.contains("chunked", ignoreCase = true) == true
            val contentLen = respHeaders["content-length"]?.toLongOrNull()
            val bodyBytes = when {
                statusCode == 204 || statusCode == 304 -> ByteArray(0)
                isChunked -> readChunkedBody(input)
                contentLen != null && contentLen >= 0L -> readFixedBody(input, contentLen)
                else -> input.readBytes()
            }
            return RawHttpResponse(
                code = statusCode,
                retryAfterRaw = respHeaders["retry-after"],
                body = bodyBytes,
            )
        } catch (te: TransportException) {
            throw te
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex_webdav $method: ${ioe.message}", ioe)
        } finally {
            runCatching { socket?.close() }
        }
    }

    private fun readAsciiLine(input: InputStream): String? {
        val baos = ByteArrayOutputStream()
        var prev = -1
        while (true) {
            val b = input.read()
            if (b < 0) {
                return if (baos.size() == 0) null else baos.toString(StandardCharsets.ISO_8859_1.name())
            }
            if (b == '\n'.code) {
                val raw = baos.toByteArray()
                val len = if (prev == '\r'.code && raw.isNotEmpty()) raw.size - 1 else raw.size
                return String(raw, 0, len, StandardCharsets.ISO_8859_1)
            }
            baos.write(b)
            prev = b
        }
    }

    private fun readFixedBody(input: InputStream, length: Long): ByteArray {
        if (length == 0L) return ByteArray(0)
        val capped = length.coerceAtMost(MAX_XML_BYTES).toInt()
        val out = ByteArrayOutputStream(capped)
        val buf = ByteArray(8 * 1024)
        var remaining = length
        while (remaining > 0L) {
            val toRead = minOf(buf.size.toLong(), remaining).toInt()
            val n = input.read(buf, 0, toRead)
            if (n < 0) break
            out.write(buf, 0, n)
            remaining -= n
        }
        return out.toByteArray()
    }

    private fun readChunkedBody(input: InputStream): ByteArray {
        val out = ByteArrayOutputStream()
        while (true) {
            val sizeLine = readAsciiLine(input) ?: break
            val hexLen = sizeLine.substringBefore(';').trim()
            val chunkSize = hexLen.toIntOrNull(16) ?: break
            if (chunkSize == 0) {
                // Consume trailing headers until blank line.
                while (true) {
                    val trailer = readAsciiLine(input) ?: break
                    if (trailer.isEmpty()) break
                }
                break
            }
            var remaining = chunkSize
            val buf = ByteArray(minOf(chunkSize, 8 * 1024))
            while (remaining > 0) {
                val n = input.read(buf, 0, minOf(buf.size, remaining))
                if (n < 0) break
                out.write(buf, 0, n)
                remaining -= n
            }
            readAsciiLine(input) // consume CRLF after chunk
        }
        return out.toByteArray()
    }

    private fun toWebDavPath(relPath: String): String {
        val cleaned = relPath.trim().trim('/')
        if (rootPrefix.isEmpty()) {
            return if (cleaned.isEmpty()) "/" else "/$cleaned"
        }
        return if (cleaned.isEmpty()) rootPrefix else "$rootPrefix/$cleaned"
    }

    private fun decodeHrefPath(href: String): String {
        val raw = runCatching {
            if (href.contains("://")) URI(href).rawPath ?: href else href
        }.getOrDefault(href)
        val decoded = runCatching {
            URLDecoder.decode(raw.replace("+", "%2B"), StandardCharsets.UTF_8.name())
        }.getOrDefault(raw)
        return Normalizer.normalize(decoded, Normalizer.Form.NFC)
    }

    private fun stripRootPrefix(decodedPath: String): String? {
        val p = decodedPath.trimEnd('/').ifEmpty { "/" }
        if (rootPrefix.isEmpty()) {
            return if (p == "/") "" else p.removePrefix("/")
        }
        if (p == rootPrefix) return ""
        val prefixSlash = "$rootPrefix/"
        if (p.startsWith(prefixSlash)) {
            return p.removePrefix(prefixSlash)
        }
        return null
    }

    private fun parseMultiStatus(xmlBytes: ByteArray): List<DavEntry> {
        if (xmlBytes.isEmpty()) return emptyList()
        val factory = DocumentBuilderFactory.newInstance().apply {
            isNamespaceAware = true
            isExpandEntityReferences = false
            isValidating = false
            runCatching { setFeature("http://apache.org/xml/features/disallow-doctype-decl", true) }
            runCatching { setFeature("http://xml.org/sax/features/external-general-entities", false) }
            runCatching { setFeature("http://xml.org/sax/features/external-parameter-entities", false) }
        }
        val doc = factory.newDocumentBuilder().parse(ByteArrayInputStream(xmlBytes))
        val respNodes = doc.documentElement.let { root ->
            val nsList = root.getElementsByTagNameNS("DAV:", "response")
            if (nsList.length > 0) nsList else root.getElementsByTagName("response")
        }
        val out = mutableListOf<DavEntry>()
        for (i in 0 until respNodes.length) {
            val respEl = respNodes.item(i) as? Element ?: continue
            val href = firstChildText(respEl, "href").trim()
            val propStats = childElementsByLocalName(respEl, "propstat")
            var chosenProp: Element? = null
            for (ps in propStats) {
                val status = firstChildText(ps, "status").trim()
                if (status.isEmpty() || status.contains(" 200 ")) {
                    chosenProp = childElementsByLocalName(ps, "prop").firstOrNull()
                    if (chosenProp != null) break
                }
            }
            if (chosenProp == null) continue

            val resType = childElementsByLocalName(chosenProp, "resourcetype").firstOrNull()
            val isDir = resType != null && childElementsByLocalName(resType, "collection").isNotEmpty()
            val len = firstChildText(chosenProp, "getcontentlength").trim().toLongOrNull() ?: 0L
            val lmRaw = firstChildText(chosenProp, "getlastmodified").trim()
            val lmMs = parseHttpDateMs(lmRaw)
            val etag = firstChildText(chosenProp, "getetag").trim().trim('"')
            val displayName = firstChildText(chosenProp, "displayname").trim()
            val quotaAvail = firstChildText(chosenProp, "quota-available-bytes").trim().toLongOrNull()
            val quotaUsed = firstChildText(chosenProp, "quota-used-bytes").trim().toLongOrNull()

            out.add(
                DavEntry(
                    href = href,
                    isDir = isDir,
                    contentLength = len,
                    lastModifiedMs = lmMs,
                    etag = etag,
                    displayName = displayName,
                    quotaAvailableBytes = quotaAvail,
                    quotaUsedBytes = quotaUsed,
                ),
            )
        }
        return out
    }

    private fun childElementsByLocalName(parent: Element, localName: String): List<Element> {
        val result = mutableListOf<Element>()
        val children = parent.childNodes
        for (i in 0 until children.length) {
            val node = children.item(i)
            if (node.nodeType == Node.ELEMENT_NODE && node is Element) {
                val name = node.localName ?: node.tagName.substringAfter(':')
                if (name.equals(localName, ignoreCase = true)) {
                    result.add(node)
                }
            }
        }
        return result
    }

    private fun firstChildText(parent: Element, localName: String): String {
        val el = childElementsByLocalName(parent, localName).firstOrNull() ?: return ""
        return el.textContent ?: ""
    }

    private fun parseHttpDateMs(raw: String): Long {
        if (raw.isEmpty()) return 0L
        return runCatching {
            ZonedDateTime.parse(raw, DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli()
        }.recoverCatching {
            ZonedDateTime.parse(raw, DateTimeFormatter.ISO_OFFSET_DATE_TIME).toInstant().toEpochMilli()
        }.getOrDefault(0L)
    }

    private fun makeHashKey(rf: RemoteFile): HashCacheKey? {
        if (rf.isDir || rf.path.isEmpty()) return null
        if (rf.etag.isEmpty() && rf.modTimeMs == 0L) return null
        return HashCacheKey(
            pathKey = TransportPath.pathKey(rf.path),
            size = rf.size,
            etag = rf.etag,
            modTimeSec = rf.modTimeMs / 1000L,
        )
    }

    private fun storeHashCache(rf: RemoteFile, md5Hex: String, sha256Hex: String) {
        val key = makeHashKey(rf) ?: return
        hashCache[key] = HashCacheVal(md5 = md5Hex, sha256 = sha256Hex)
    }

    private fun enrichFromHashCache(rf: RemoteFile): RemoteFile {
        val key = makeHashKey(rf) ?: return rf
        val cached = hashCache[key] ?: return rf
        hashHits.incrementAndGet()
        return rf.copy(md5 = cached.md5, sha256 = cached.sha256)
    }

    private fun mapHttpError(code: Int, retryAfterRaw: String?, body: String): Exception {
        val detail = buildString {
            append("yandex_webdav HTTP ").append(code)
            val trimmed = body.trim()
            if (trimmed.isNotEmpty() && !trimmed.startsWith("<")) {
                append(": ").append(trimmed.take(200))
            }
        }
        return when (code) {
            401 -> TransportException.Unauthorized(detail)
            403 -> TransportException.Forbidden(detail)
            404 -> TransportException.NotFound(detail)
            409, 412 -> TransportException.Conflict(detail)
            423, 429 -> TransportException.RateLimited(retryAfterMs = parseRetryAfterMs(retryAfterRaw), message = detail)
            507 -> TransportException.QuotaExceeded(detail)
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

    private class HashCachingInputStream(
        input: InputStream,
        private val md5: MessageDigest,
        private val sha256: MessageDigest,
        private val expectedSize: Long,
        private val onComplete: (String, String) -> Unit,
    ) : FilterInputStream(input) {
        private var totalRead = 0L
        private var recorded = false

        override fun read(): Int {
            val b = super.read()
            if (b >= 0) {
                totalRead++
                val byteVal = b.toByte()
                md5.update(byteVal)
                sha256.update(byteVal)
            } else {
                maybeFinish()
            }
            return b
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            val n = super.read(b, off, len)
            if (n > 0) {
                totalRead += n
                md5.update(b, off, n)
                sha256.update(b, off, n)
            } else if (n < 0) {
                maybeFinish()
            }
            return n
        }

        private fun maybeFinish() {
            if (recorded) return
            recorded = true
            if (expectedSize == 0L || totalRead == expectedSize) {
                onComplete(toHex(md5.digest()), toHex(sha256.digest()))
            }
        }
    }

    private data class RawHttpResponse(
        val code: Int,
        val retryAfterRaw: String?,
        val body: ByteArray,
    ) {
        fun bodyText(): String = String(body, StandardCharsets.UTF_8)
    }

    private data class DavEntry(
        val href: String,
        val isDir: Boolean,
        val contentLength: Long,
        val lastModifiedMs: Long,
        val etag: String,
        val displayName: String,
        val quotaAvailableBytes: Long?,
        val quotaUsedBytes: Long?,
    )

    private data class HashCacheKey(
        val pathKey: String,
        val size: Long,
        val etag: String,
        val modTimeSec: Long,
    )

    private data class HashCacheVal(
        val md5: String,
        val sha256: String,
    )

    companion object {
        const val DEFAULT_BASE_URL = "https://webdav.yandex.ru"
        const val DEFAULT_ROOT_PATH = "/MyReader"
        private const val MAX_XML_BYTES = 8L * 1024L * 1024L

        fun normalizeRootPrefix(raw: String): String {
            val trimmed = raw.trim().trim('/')
            if (trimmed.isEmpty() || trimmed == ".") return ""
            return "/" + Normalizer.normalize(trimmed, Normalizer.Form.NFC)
        }

        fun joinWebDavUrl(baseUrl: String, davPath: String): String {
            val trailingSlash = davPath.endsWith("/") && davPath != "/"
            val trimmed = davPath.trim('/')
            if (trimmed.isEmpty()) return "$baseUrl/"
            val encoded = trimmed.split('/').joinToString("/") { seg ->
                URLEncoder.encode(seg, StandardCharsets.UTF_8.name()).replace("+", "%20")
            }
            val out = "$baseUrl/$encoded"
            return if (trailingSlash) "$out/" else out
        }

        private fun isTempWebDavName(name: String): Boolean {
            val lower = name.trim().lowercase(Locale.ROOT)
            return lower.endsWith(".tmp") || lower.startsWith(".tmp-")
        }

        private fun toHex(bytes: ByteArray): String =
            bytes.joinToString("") { "%02x".format(it) }
    }
}
