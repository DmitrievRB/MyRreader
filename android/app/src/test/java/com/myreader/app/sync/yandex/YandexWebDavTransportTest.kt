package com.myreader.app.sync.yandex

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.SecretCipher
import com.myreader.app.sync.SyncCredentialStore
import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.RetryingTransport
import com.myreader.app.sync.transport.RetryPolicy
import com.myreader.app.sync.transport.SyncTransportContractTest
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.readAllBytes
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.BufferedInputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.text.Normalizer
import java.time.Instant
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.util.Base64
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

class YandexWebDavTransportTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private var server: TinyDavHttpServer? = null

    @After
    fun tearDown() {
        server?.stop()
        server = null
    }

    @Test
    fun `yandex webdav transport passes shared contract suite`() = runTest {
        val fake = FakeWebDavServer(login = "reader@yandex.ru", appPassword = "app-pass-123")
        server = fake.server
        val transport = YandexWebDavTransport(
            credentialsProvider = {
                YandexWebDavCredentials(
                    login = "reader@yandex.ru",
                    appPassword = "app-pass-123",
                    baseUrl = fake.baseUrl,
                )
            },
            baseUrl = fake.baseUrl,
        )
        SyncTransportContractTest().runContractSuite { transport }
    }

    @Test
    fun `yandex webdav put uses tmp then move overwrite T and local hash cache`() = runTest {
        val fake = FakeWebDavServer(login = "user@yandex.ru", appPassword = "secret-pw")
        server = fake.server
        val transport = YandexWebDavTransport(
            credentialsProvider = {
                YandexWebDavCredentials(
                    login = "user@yandex.ru",
                    appPassword = "secret-pw",
                    baseUrl = fake.baseUrl,
                )
            },
            baseUrl = fake.baseUrl,
        )

        val payload = "webdav-atomic-upload-payload-12345".toByteArray(StandardCharsets.UTF_8)
        val meta = transport.putBytes("Books/novel test.fb2", payload)

        assertEquals(listOf("/MyReader/Books/novel test.fb2.tmp"), fake.putPaths)
        assertEquals(1, fake.moves.size)
        assertEquals("/MyReader/Books/novel test.fb2.tmp", fake.moves[0].src)
        assertEquals("/MyReader/Books/novel test.fb2", fake.moves[0].dst)
        assertEquals("T", fake.moves[0].overwrite)

        val expectedMd5 = hexHash("MD5", payload)
        val expectedSha = hexHash("SHA-256", payload)
        assertEquals(expectedMd5, meta.md5)
        assertEquals(expectedSha, meta.sha256)

        // Stat & List hit local hash cache.
        val beforeHits = transport.hashCacheHits()
        val stat = transport.stat("Books/novel test.fb2")
        assertEquals(expectedMd5, stat.md5)
        assertEquals(expectedSha, stat.sha256)

        val listed = transport.list("Books")
        assertEquals(1, listed.size)
        assertEquals(expectedMd5, listed[0].md5)
        assertTrue(transport.hashCacheHits() >= beforeHits + 2L)

        // Remote change invalidates cache key; open re-populates it.
        val updated = "changed-by-desktop".toByteArray(StandardCharsets.UTF_8)
        fake.overwriteRaw("/MyReader/Books/novel test.fb2", updated, etag = "new-etag-99")

        val statChanged = transport.stat("Books/novel test.fb2")
        assertEquals("", statChanged.md5)

        val (readBytes, _) = transport.readAllBytes("Books/novel test.fb2", 1024L)
        assertArrayEquals(updated, readBytes)

        val statAfterOpen = transport.stat("Books/novel test.fb2")
        assertEquals(hexHash("MD5", updated), statAfterOpen.md5)
    }

    @Test
    fun `yandex webdav retry rewinds bodyProvider and maps HTTP errors`() = runTest {
        val fake = FakeWebDavServer(login = "user@yandex.ru", appPassword = "secret-pw")
        server = fake.server
        val inner = YandexWebDavTransport(
            credentialsProvider = {
                YandexWebDavCredentials(
                    login = "user@yandex.ru",
                    appPassword = "secret-pw",
                    baseUrl = fake.baseUrl,
                )
            },
            baseUrl = fake.baseUrl,
        )

        fake.failNextPutStatus = 429
        val providerCalls = AtomicInteger(0)
        val retrying = RetryingTransport(
            inner = inner,
            policy = RetryPolicy(
                maxAttempts = 3,
                baseDelayMs = 1L,
                maxDelayMs = 5L,
                jitterMs = 0L,
                sleeper = { },
            ),
        )
        val payload = "retry-webdav-body".toByteArray(StandardCharsets.UTF_8)
        retrying.put("Books/retry.fb2", payload.size.toLong(), PutOptions()) {
            providerCalls.incrementAndGet()
            ByteArrayInputStream(payload)
        }
        assertEquals(2, providerCalls.get())
        assertArrayEquals(payload, retrying.readAllBytes("Books/retry.fb2", 1024L).first)

        val cases = listOf(
            401 to TransportException.Unauthorized::class,
            403 to TransportException.Forbidden::class,
            409 to TransportException.Conflict::class,
            423 to TransportException.RateLimited::class,
            429 to TransportException.RateLimited::class,
            507 to TransportException.QuotaExceeded::class,
        )
        for ((status, expectedClass) in cases) {
            fake.nextStatus = status
            fake.nextRetryAfter = if (status == 429) "3" else null
            val err = runCatching { inner.ping() }.exceptionOrNull()
            assertTrue("Expected $expectedClass for HTTP $status, got $err", expectedClass.isInstance(err))
            if (status == 429) {
                assertEquals(3_000L, (err as TransportException.RateLimited).retryAfterMs)
            }
        }
    }

    @Test
    fun `yandex webdav retries HTTP 423 and caches ensured dirs`() = runTest {
        val fake = FakeWebDavServer(login = "user@yandex.ru", appPassword = "secret-pw")
        server = fake.server
        val inner = YandexWebDavTransport(
            credentialsProvider = {
                YandexWebDavCredentials(
                    login = "user@yandex.ru",
                    appPassword = "secret-pw",
                    baseUrl = fake.baseUrl,
                )
            },
            baseUrl = fake.baseUrl,
        )
        val retrying = RetryingTransport(
            inner = inner,
            policy = RetryPolicy(
                maxAttempts = 3,
                baseDelayMs = 1L,
                maxDelayMs = 5L,
                jitterMs = 0L,
                sleeper = { },
            ),
        )

        fake.failNextPutStatus = 423
        val payload1 = "locked-then-ok-1".toByteArray(StandardCharsets.UTF_8)
        val payload2 = "second-upload-2".toByteArray(StandardCharsets.UTF_8)
        retrying.put("Books/a.fb2", payload1.size.toLong(), PutOptions()) { ByteArrayInputStream(payload1) }
        retrying.put("Books/b.fb2", payload2.size.toLong(), PutOptions()) { ByteArrayInputStream(payload2) }

        assertEquals(listOf("/MyReader", "/MyReader/Books"), fake.mkcolPaths)
    }

    @Test
    fun `yandex webdav credential store encrypts and clears secrets`() {
        val filesDir = tempFolder.newFolder("files")
        val cacheDir = tempFolder.newFolder("cache")
        val storage = AppStorage(filesDir, cacheDir).apply { ensureDirectories() }
        val xorCipher = object : SecretCipher {
            override fun encrypt(plaintext: ByteArray): ByteArray =
                plaintext.map { (it.toInt() xor 0x5A).toByte() }.toByteArray()

            override fun decrypt(ciphertext: ByteArray): ByteArray =
                ciphertext.map { (it.toInt() xor 0x5A).toByte() }.toByteArray()
        }
        val store = SyncCredentialStore(storage = storage, cipher = xorCipher)
        val webDavStore = YandexWebDavCredentialStore(store)

        assertNull(webDavStore.load())
        webDavStore.save("archivist@yandex.ru", "app-secret-pass")

        // Verify raw encrypted file does not contain plaintext password.
        val encryptedFile = File(filesDir, SyncCredentialStore.SECRETS_FILE_NAME)
        assertTrue(encryptedFile.isFile)
        assertTrue(!encryptedFile.readText(StandardCharsets.UTF_8).contains("app-secret-pass"))

        val reloaded = YandexWebDavCredentialStore(SyncCredentialStore(storage = storage, cipher = xorCipher))
        val creds = reloaded.load()
        assertEquals("archivist@yandex.ru", creds?.login)
        assertEquals("app-secret-pass", creds?.appPassword)

        reloaded.clear()
        assertNull(reloaded.load())
    }

    private fun hexHash(algo: String, bytes: ByteArray): String =
        MessageDigest.getInstance(algo).digest(bytes).joinToString("") { "%02x".format(it) }

    private data class MoveRecord(val src: String, val dst: String, val overwrite: String)

    private class DavEntry(
        val isDir: Boolean,
        var data: ByteArray = ByteArray(0),
        var etag: String = "",
        var modTime: Instant = Instant.now(),
    )

    private data class TinyReq(
        val method: String,
        val rawPath: String,
        val headers: Map<String, String>,
        val body: ByteArray,
    )

    private data class TinyResp(
        val status: Int,
        val body: ByteArray = ByteArray(0),
        val headers: Map<String, String> = emptyMap(),
    )

    private class TinyDavHttpServer(
        private val handler: (TinyReq) -> TinyResp,
    ) {
        private val socket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        private val running = AtomicBoolean(true)
        private val pool = Executors.newCachedThreadPool()

        val port: Int get() = socket.localPort

        init {
            pool.execute {
                while (running.get()) {
                    val client = runCatching { socket.accept() }.getOrNull() ?: break
                    pool.execute { handleClient(client) }
                }
            }
        }

        fun stop() {
            running.set(false)
            runCatching { socket.close() }
            pool.shutdownNow()
        }

        private fun handleClient(client: Socket) {
            client.use { s ->
                s.soTimeout = 5_000
                val input = BufferedInputStream(s.getInputStream())
                val requestLine = readLine(input) ?: return
                val parts = requestLine.split(' ')
                if (parts.size < 2) return
                val method = parts[0]
                val uri = URI(parts[1])
                val headers = linkedMapOf<String, String>()
                while (true) {
                    val line = readLine(input) ?: break
                    if (line.isEmpty()) break
                    val idx = line.indexOf(':')
                    if (idx > 0) {
                        headers[line.substring(0, idx).trim().lowercase(Locale.ROOT)] =
                            line.substring(idx + 1).trim()
                    }
                }
                val contentLength = headers["content-length"]?.toIntOrNull() ?: 0
                val body = if (contentLength > 0) readExact(input, contentLength) else ByteArray(0)
                val resp = runCatching {
                    handler(TinyReq(method, uri.rawPath ?: uri.path ?: "/", headers, body))
                }.getOrElse {
                    TinyResp(500, (it.message ?: "internal error").toByteArray(StandardCharsets.UTF_8))
                }
                writeResponse(s.getOutputStream(), resp)
            }
        }

        private fun readLine(input: BufferedInputStream): String? {
            val out = ByteArrayOutputStream()
            var any = false
            while (true) {
                val b = input.read()
                if (b < 0) return if (any) out.toString(StandardCharsets.ISO_8859_1.name()) else null
                any = true
                if (b == '\n'.code) break
                if (b != '\r'.code) out.write(b)
            }
            return out.toString(StandardCharsets.ISO_8859_1.name())
        }

        private fun readExact(input: BufferedInputStream, length: Int): ByteArray {
            val buf = ByteArray(length)
            var off = 0
            while (off < length) {
                val r = input.read(buf, off, length - off)
                if (r < 0) break
                off += r
            }
            return if (off == length) buf else buf.copyOf(off)
        }

        private fun writeResponse(out: OutputStream, resp: TinyResp) {
            val sb = StringBuilder()
            sb.append("HTTP/1.1 ").append(resp.status).append(' ').append(reasonPhrase(resp.status)).append("\r\n")
            resp.headers.forEach { (k, v) -> sb.append(k).append(": ").append(v).append("\r\n") }
            sb.append("Content-Length: ").append(resp.body.size).append("\r\n")
            sb.append("Connection: close\r\n\r\n")
            out.write(sb.toString().toByteArray(StandardCharsets.ISO_8859_1))
            if (resp.body.isNotEmpty() && resp.status != 204) {
                out.write(resp.body)
            }
            out.flush()
        }

        private fun reasonPhrase(code: Int): String = when (code) {
            200 -> "OK"
            201 -> "Created"
            204 -> "No Content"
            207 -> "Multi-Status"
            400 -> "Bad Request"
            401 -> "Unauthorized"
            403 -> "Forbidden"
            404 -> "Not Found"
            405 -> "Method Not Allowed"
            409 -> "Conflict"
            412 -> "Precondition Failed"
            423 -> "Locked"
            429 -> "Too Many Requests"
            507 -> "Insufficient Storage"
            else -> "Error"
        }
    }

    private class FakeWebDavServer(login: String, appPassword: String) {
        private val entries = ConcurrentHashMap<String, DavEntry>()
        private val canonicalPaths = ConcurrentHashMap<String, String>()
        private val etagSeq = AtomicLong(1L)
        private val validAuth = "Basic " + Base64.getEncoder()
            .encodeToString("$login:$appPassword".toByteArray(StandardCharsets.UTF_8))

        val putPaths = mutableListOf<String>()
        val mkcolPaths = mutableListOf<String>()
        val moves = mutableListOf<MoveRecord>()

        @Volatile
        var nextStatus: Int? = null

        @Volatile
        var nextRetryAfter: String? = null

        @Volatile
        var failNextPutStatus: Int? = null

        val server: TinyDavHttpServer = TinyDavHttpServer { req -> handle(req) }

        val baseUrl: String
            get() = "http://127.0.0.1:${server.port}"

        init {
            entries["/"] = DavEntry(isDir = true)
            canonicalPaths["/"] = "/"
        }

        fun overwriteRaw(canonPath: String, data: ByteArray, etag: String) {
            val (key, canon) = normPath(canonPath)
            entries[key] = DavEntry(isDir = false, data = data, etag = etag, modTime = Instant.now())
            canonicalPaths[key] = canon
        }

        private fun handle(req: TinyReq): TinyResp {
            val forced = nextStatus
            if (forced != null) {
                nextStatus = null
                val ra = nextRetryAfter
                nextRetryAfter = null
                val hdrs = if (ra != null) mapOf("Retry-After" to ra) else emptyMap()
                return textResp(forced, "forced error", hdrs)
            }
            val auth = req.headers["authorization"]
            if (auth != validAuth) {
                return textResp(401, "Unauthorized")
            }
            val reqPath = URLDecoder.decode(req.rawPath.replace("+", "%2B"), StandardCharsets.UTF_8.name())
            return when (req.method.uppercase(Locale.ROOT)) {
                "PROPFIND" -> handlePropfind(req, reqPath)
                "MKCOL" -> handleMkcol(reqPath)
                "PUT" -> handlePut(req, reqPath)
                "GET" -> handleGet(reqPath)
                "MOVE" -> handleMove(req, reqPath)
                "DELETE" -> handleDelete(reqPath)
                else -> textResp(405, "Method Not Allowed")
            }
        }

        private fun handlePropfind(req: TinyReq, reqPath: String): TinyResp {
            val depth = req.headers["depth"]?.trim().orEmpty().ifEmpty { "1" }
            val (key, canon) = normPath(reqPath)
            val entry = entries[key] ?: return textResp(404, "Not Found")

            val responses = mutableListOf<String>()
            responses.add(formatResponse(canon, entry, includeQuota = key == "/"))
            if (depth == "1" && entry.isDir) {
                val prefix = if (canon == "/") "/" else "$canon/"
                canonicalPaths.entries
                    .filter { (k, c) ->
                        k != key && c.startsWith(prefix) && !c.removePrefix(prefix).contains('/')
                    }
                    .sortedBy { it.value }
                    .forEach { (ck, cCanon) ->
                        entries[ck]?.let { responses.add(formatResponse(cCanon, it, includeQuota = false)) }
                    }
            }
            val xml = """<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">${responses.joinToString("")}</D:multistatus>"""
            return TinyResp(
                status = 207,
                body = xml.toByteArray(StandardCharsets.UTF_8),
                headers = mapOf("Content-Type" to "application/xml; charset=utf-8"),
            )
        }

        private fun formatResponse(canonPath: String, e: DavEntry, includeQuota: Boolean): String {
            var href = YandexWebDavTransport.joinWebDavUrl("", canonPath)
            if (e.isDir && !href.endsWith("/")) href += "/"
            val name = if (canonPath == "/") "" else canonPath.substringAfterLast('/')
            val props = StringBuilder()
            if (e.isDir) {
                props.append("<D:resourcetype><D:collection/></D:resourcetype>")
            } else {
                props.append("<D:resourcetype/>")
                props.append("<D:getcontentlength>${e.data.size}</D:getcontentlength>")
                if (e.etag.isNotEmpty()) {
                    props.append("""<D:getetag>"${xmlEsc(e.etag)}"</D:getetag>""")
                }
            }
            val lm = DateTimeFormatter.RFC_1123_DATE_TIME.withZone(ZoneOffset.UTC).format(e.modTime)
            props.append("<D:getlastmodified>$lm</D:getlastmodified>")
            if (name.isNotEmpty()) {
                props.append("<D:displayname>${xmlEsc(name)}</D:displayname>")
            }
            if (includeQuota) {
                props.append("<D:quota-used-bytes>1048576</D:quota-used-bytes>")
                props.append("<D:quota-available-bytes>5368709120</D:quota-available-bytes>")
            }
            return "<D:response><D:href>${xmlEsc(href)}</D:href><D:propstat><D:prop>$props</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>"
        }

        private fun handleMkcol(reqPath: String): TinyResp {
            val (key, canon) = normPath(reqPath)
            mkcolPaths.add(canon)
            val existing = entries[key]
            if (existing != null) {
                return if (existing.isDir) textResp(405, "Exists") else textResp(409, "Conflict")
            }
            val parent = canon.substringBeforeLast('/', "")
            val (pKey, _) = normPath(if (parent.isEmpty()) "/" else parent)
            val pEntry = entries[pKey]
            if (pEntry == null || !pEntry.isDir) {
                return textResp(409, "Missing Parent")
            }
            entries[key] = DavEntry(isDir = true)
            canonicalPaths[key] = canon
            return TinyResp(201)
        }

        private fun handlePut(req: TinyReq, reqPath: String): TinyResp {
            val forcedPut = failNextPutStatus
            if (forcedPut != null) {
                failNextPutStatus = null
                return textResp(forcedPut, "Rate limited")
            }
            val (key, canon) = normPath(reqPath)
            synchronized(putPaths) { putPaths.add(canon) }
            val parent = canon.substringBeforeLast('/', "")
            val (pKey, _) = normPath(if (parent.isEmpty()) "/" else parent)
            val pEntry = entries[pKey]
            if (pEntry == null || !pEntry.isDir) {
                return textResp(409, "Missing Parent")
            }
            val etag = "${etagSeq.incrementAndGet()}-${req.body.size}"
            entries[key] = DavEntry(isDir = false, data = req.body, etag = etag, modTime = Instant.now())
            canonicalPaths[key] = canon
            return TinyResp(201)
        }

        private fun handleGet(reqPath: String): TinyResp {
            val (key, _) = normPath(reqPath)
            val entry = entries[key]
            if (entry == null || entry.isDir) {
                return textResp(404, "Not Found")
            }
            val hdrs = if (entry.etag.isNotEmpty()) mapOf("ETag" to "\"${entry.etag}\"") else emptyMap()
            return TinyResp(200, entry.data, hdrs)
        }

        private fun handleMove(req: TinyReq, reqPath: String): TinyResp {
            val (srcKey, srcCanon) = normPath(reqPath)
            val destRaw = req.headers["destination"]?.trim().orEmpty()
            if (destRaw.isEmpty()) return textResp(400, "Missing Destination")
            val destUri = URI(destRaw)
            val destDecoded = URLDecoder.decode((destUri.rawPath ?: destUri.path).replace("+", "%2B"), StandardCharsets.UTF_8.name())
            val (dstKey, dstCanon) = normPath(destDecoded)
            val overwrite = req.headers["overwrite"]?.trim().orEmpty().ifEmpty { "T" }
            synchronized(moves) { moves.add(MoveRecord(srcCanon, dstCanon, overwrite)) }

            val srcEntry = entries[srcKey] ?: return textResp(404, "Not Found")
            val dstParent = dstCanon.substringBeforeLast('/', "")
            val (pKey, _) = normPath(if (dstParent.isEmpty()) "/" else dstParent)
            val pEntry = entries[pKey]
            if (pEntry == null || !pEntry.isDir) {
                return textResp(409, "Conflict")
            }
            val dstExists = entries.containsKey(dstKey)
            if (dstExists && !overwrite.equals("T", ignoreCase = true)) {
                return textResp(412, "Precondition Failed")
            }
            entries.remove(srcKey)
            canonicalPaths.remove(srcKey)
            entries[dstKey] = srcEntry
            canonicalPaths[dstKey] = dstCanon
            return TinyResp(if (dstExists) 204 else 201)
        }

        private fun handleDelete(reqPath: String): TinyResp {
            val (key, _) = normPath(reqPath)
            if (!entries.containsKey(key)) return textResp(404, "Not Found")
            entries.remove(key)
            canonicalPaths.remove(key)
            return TinyResp(204)
        }

        private fun normPath(raw: String): Pair<String, String> {
            var p = Normalizer.normalize(raw.trim(), Normalizer.Form.NFC)
            if (p.isEmpty() || p == "/") return "/" to "/"
            if (!p.startsWith("/")) p = "/$p"
            p = p.trimEnd('/').ifEmpty { "/" }
            return p.lowercase(Locale.ROOT) to p
        }

        private fun textResp(status: Int, text: String, extraHeaders: Map<String, String> = emptyMap()): TinyResp =
            TinyResp(status, text.toByteArray(StandardCharsets.UTF_8), extraHeaders)

        private fun xmlEsc(s: String): String =
            s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace("\"", "&quot;")
    }
}
