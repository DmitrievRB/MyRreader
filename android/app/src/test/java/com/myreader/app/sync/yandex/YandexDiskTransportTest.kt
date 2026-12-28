package com.myreader.app.sync.yandex

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.SecretCipher
import com.myreader.app.sync.SyncCredentialStore
import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.RetryingTransport
import com.myreader.app.sync.transport.RetryPolicy
import com.myreader.app.sync.transport.SyncTransportContractTest
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.readAllBytes
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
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
import java.time.Instant
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

class YandexDiskTransportTest {

    private var server: TinyHttpServer? = null

    @After
    fun tearDown() {
        server?.stop()
        server = null
    }

    @Test
    fun `yandex disk transport passes shared contract suite`() = runTest {
        val fake = FakeYandexServer(validToken = "tok-ok", asyncMoves = true, asyncDels = true)
        server = fake.server
        val tokens = StaticTokenSource("tok-ok")
        val transport = YandexDiskTransport(
            tokens = tokens,
            apiBaseUrl = "${fake.baseUrl}/v1/disk",
            operationPollIntervalMs = 2L,
            pageSize = 10,
        )
        SyncTransportContractTest().runContractSuite { transport }
    }

    @Test
    fun `yandex pagination, upload href retry, no auth leak, and error mapping`() = runTest {
        val fake = FakeYandexServer(validToken = "tok-ok")
        server = fake.server
        val inner = YandexDiskTransport(
            tokens = StaticTokenSource("tok-ok"),
            apiBaseUrl = "${fake.baseUrl}/v1/disk",
            operationPollIntervalMs = 2L,
            pageSize = 12,
        )

        // Pagination (> 2 pages)
        val total = 30
        for (i in 0 until total) {
            inner.putBytes("Books/item_${i.toString().padStart(2, '0')}.fb2", "b$i".toByteArray())
        }
        val listed = inner.list("Books")
        assertEquals(total, listed.size)
        assertTrue("Expected >= 3 paginated list requests", fake.listCalls.get() >= 3)

        // Download must not leak Authorization header to storage URL
        inner.readAllBytes("Books/item_00.fb2", 1024L)
        assertTrue("Authorization header leaked to storage: ${fake.authLeakedPaths}", fake.authLeakedPaths.isEmpty())

        // Retry requests fresh upload href and invokes bodyProvider again
        fake.failNextUploadWith429 = true
        val beforeUploads = fake.uploadHrefCalls.get()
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
        val payload = "retry-payload-yandex-12345".toByteArray(StandardCharsets.UTF_8)
        retrying.put("Books/retry.fb2", payload.size.toLong(), PutOptions()) {
            providerCalls.incrementAndGet()
            ByteArrayInputStream(payload)
        }
        assertEquals(2, fake.uploadHrefCalls.get() - beforeUploads)
        assertEquals(2, providerCalls.get())
        assertArrayEquals(payload, retrying.readAllBytes("Books/retry.fb2", 1024L).first)

        // Error mapping: 429 retry-after, 507 quota, 403 fallback
        fake.nextStatus = 429 to """{"error":"TooManyRequestsError","message":"slow"}"""
        fake.nextRetryAfter = "4"
        val rlErr = runCatching { inner.ping() }.exceptionOrNull()
        assertTrue(rlErr is TransportException.RateLimited)
        assertEquals(4_000L, (rlErr as TransportException.RateLimited).retryAfterMs)

        fake.nextStatus = 507 to """{"error":"DiskStorageQuotaExhaustedError","message":"full"}"""
        assertTrue(runCatching { inner.ping() }.exceptionOrNull() is TransportException.QuotaExceeded)

        fake.nextStatus = 403 to """{"error":"ForbiddenError","message":"no disk.info"}"""
        val fallbackQuota = inner.ping()
        assertFalse(fallbackQuota.known)

        // Async move failure
        fake.asyncMoves = true
        fake.failNextOp = true
        inner.putBytes("Books/src.txt", "data".toByteArray())
        val moveErr = runCatching { inner.move("Books/src.txt", "Books/dst.txt") }.exceptionOrNull()
        assertTrue("Expected failed async op error, got $moveErr", moveErr?.message?.contains("failed") == true)
    }

    @Test
    fun `yandex oauth device code, pkce verification_code, and single-shot 401 refresh`() = runTest {
        val fake = FakeYandexServer(validToken = "fresh-tok")
        server = fake.server

        val tmpDir = File.createTempFile("myreader-yandex-test", "").apply {
            delete()
            mkdirs()
        }
        val cacheDir = File(tmpDir, "cache").apply { mkdirs() }
        try {
            val storage = AppStorage(tmpDir, cacheDir)
            val store = SyncCredentialStore(storage, cipher = PassThroughCipher())
            val auth = YandexAuthManager(
                credentialStore = store,
                clientId = "cid-test",
                clientSecret = "csec-test",
                oauthBaseUrl = "${fake.baseUrl}/oauth",
            )

            // Device code flow with one pending poll
            val dc = auth.startDeviceAuth(deviceId = "android-1", deviceName = "TestPhone")
            assertEquals("ABCD-1234", dc.userCode)
            val devTok = auth.pollDeviceToken(dc.deviceCode, intervalMs = 2L)
            assertEquals("expired-tok", devTok.accessToken)
            assertTrue(auth.isConnected())

            // Disk API rejects expired-tok -> single-shot refresh -> persists fresh-tok
            val transport = YandexDiskTransport(
                tokens = auth,
                apiBaseUrl = "${fake.baseUrl}/v1/disk",
                operationPollIntervalMs = 2L,
            )
            val quota = transport.ping()
            assertTrue(quota.known)
            assertEquals(1, fake.refreshCalls.get())
            assertEquals("fresh-tok", auth.loadToken()?.accessToken)
            assertEquals("ref-2", auth.loadToken()?.refreshToken)

            // PKCE + verification_code fallback
            val pkce = auth.generatePkce()
            val url = auth.buildAuthorizeUrl(pkce.challenge, "st-1")
            assertTrue(url.contains("verification_code"))
            val pkceTok = auth.exchangeCode("manual-code", pkce.verifier)
            assertEquals("pkce-tok", pkceTok.accessToken)
            assertEquals("123***890", YandexAuthManager.maskSecret("1234567890"))
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    @Test
    fun pollDeviceTokenRetriesOnTransientNetworkAnd5xxErrors() = runTest {
        val attempts = AtomicInteger(0)
        val srv = TinyHttpServer { req ->
            if (req.method == "POST" && req.path == "/oauth/token") {
                when (attempts.incrementAndGet()) {
                    1 -> TinyHttpServer.TinyResponse(
                        503,
                        """{"error":"temporarily_unavailable"}""".toByteArray(StandardCharsets.UTF_8),
                    )
                    2 -> TinyHttpServer.TinyResponse(
                        400,
                        """{"error":"authorization_pending"}""".toByteArray(StandardCharsets.UTF_8),
                    )
                    else -> TinyHttpServer.TinyResponse(
                        200,
                        """{"access_token":"resumed-tok","refresh_token":"ref-ok","token_type":"bearer","expires_in":3600}"""
                            .toByteArray(StandardCharsets.UTF_8),
                    )
                }
            } else {
                TinyHttpServer.TinyResponse(404, """{"error":"not_found"}""".toByteArray(StandardCharsets.UTF_8))
            }
        }
        server = srv

        val tmpDir = File.createTempFile("myreader-yandex-poll-retry", "").apply {
            delete()
            mkdirs()
        }
        val cacheDir = File(tmpDir, "cache").apply { mkdirs() }
        try {
            val storage = AppStorage(tmpDir, cacheDir)
            val store = SyncCredentialStore(storage, cipher = PassThroughCipher())
            val auth = YandexAuthManager(
                credentialStore = store,
                clientId = "cid-test",
                oauthBaseUrl = "http://127.0.0.1:${srv.port}/oauth",
            )
            val tok = auth.pollDeviceToken(
                deviceCode = "dev-code-1",
                intervalMs = 5L,
                expiresInSec = 60,
            )
            assertEquals("resumed-tok", tok.accessToken)
            assertEquals("ref-ok", tok.refreshToken)
            assertEquals(3, attempts.get())
            assertTrue(auth.isConnected())
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    @Test
    fun pollDeviceTokenWakesImmediatelyAfterOfflineError() = runTest {
        val attempts = AtomicInteger(0)
        val srv = TinyHttpServer { req ->
            if (req.method == "POST" && req.path == "/oauth/token") {
                when (attempts.incrementAndGet()) {
                    1 -> TinyHttpServer.TinyResponse(
                        502,
                        """{"error":"bad_gateway"}""".toByteArray(StandardCharsets.UTF_8),
                    )
                    else -> TinyHttpServer.TinyResponse(
                        200,
                        """{"access_token":"woken-tok","refresh_token":"ref-w","token_type":"bearer","expires_in":3600}"""
                            .toByteArray(StandardCharsets.UTF_8),
                    )
                }
            } else {
                TinyHttpServer.TinyResponse(404, """{"error":"not_found"}""".toByteArray(StandardCharsets.UTF_8))
            }
        }
        server = srv

        val tmpDir = File.createTempFile("myreader-yandex-poll-wake", "").apply {
            delete()
            mkdirs()
        }
        val cacheDir = File(tmpDir, "cache").apply { mkdirs() }
        try {
            val storage = AppStorage(tmpDir, cacheDir)
            val store = SyncCredentialStore(storage, cipher = PassThroughCipher())
            val auth = YandexAuthManager(
                credentialStore = store,
                clientId = "cid-test",
                oauthBaseUrl = "http://127.0.0.1:${srv.port}/oauth",
            )
            val wake = Channel<Unit>(Channel.CONFLATED)
            val startWall = System.currentTimeMillis()
            val waker = launch {
                delay(150L)
                wake.trySend(Unit)
            }
            val tok = auth.pollDeviceToken(
                deviceCode = "dev-code-wake",
                intervalMs = 30_000L,
                expiresInSec = 60,
                wakeSignal = wake,
            )
            waker.cancel()
            val elapsedMs = System.currentTimeMillis() - startWall
            assertEquals("woken-tok", tok.accessToken)
            assertEquals(2, attempts.get())
            assertTrue("expected immediate wake, got ${elapsedMs}ms", elapsedMs < 5_000L)
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    @Test
    fun pollDeviceTokenThrowsOfflineWhenDeadlineExpiresDuringOutage() = runTest {
        val fakeNow = AtomicLong(1_000L)
        val tmpDir = File.createTempFile("myreader-yandex-poll-offline", "").apply {
            delete()
            mkdirs()
        }
        val cacheDir = File(tmpDir, "cache").apply { mkdirs() }
        try {
            val storage = AppStorage(tmpDir, cacheDir)
            val store = SyncCredentialStore(storage, cipher = PassThroughCipher())
            val srv = TinyHttpServer {
                fakeNow.addAndGet(15_000L)
                TinyHttpServer.TinyResponse(
                    503,
                    """{"error":"temporarily_unavailable"}""".toByteArray(StandardCharsets.UTF_8),
                )
            }
            server = srv
            val auth = YandexAuthManager(
                credentialStore = store,
                clientId = "cid-test",
                oauthBaseUrl = "http://127.0.0.1:${srv.port}/oauth",
                nowMs = { fakeNow.get() },
            )
            var thrown: Throwable? = null
            try {
                auth.pollDeviceToken(
                    deviceCode = "dev-code-exp",
                    intervalMs = 5L,
                    expiresInSec = 10,
                )
            } catch (t: Throwable) {
                thrown = t
            }
            assertTrue("expected TransportException.Offline, got $thrown", thrown is TransportException.Offline)
            assertFalse(auth.isConnected())
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    @Test
    fun pollDeviceTokenSurvivesIoExceptionFromClosedServer() = runTest {
        val srv = TinyHttpServer {
            TinyHttpServer.TinyResponse(
                200,
                """{"access_token":"recovered-tok","refresh_token":"ref-r","token_type":"bearer","expires_in":3600}"""
                    .toByteArray(StandardCharsets.UTF_8),
            )
        }
        val port = srv.port
        srv.stop()

        val fakeNow = AtomicLong(0L)
        val tmpDir = File.createTempFile("myreader-yandex-poll-ioe", "").apply {
            delete()
            mkdirs()
        }
        val cacheDir = File(tmpDir, "cache").apply { mkdirs() }
        try {
            val storage = AppStorage(tmpDir, cacheDir)
            val store = SyncCredentialStore(storage, cipher = PassThroughCipher())
            val auth = YandexAuthManager(
                credentialStore = store,
                clientId = "cid-test",
                oauthBaseUrl = "http://127.0.0.1:$port/oauth",
                nowMs = { fakeNow.addAndGet(15_000L) },
            )
            var thrown: Throwable? = null
            try {
                auth.pollDeviceToken(
                    deviceCode = "dev-code-ioe",
                    intervalMs = 5L,
                    expiresInSec = 10,
                )
            } catch (t: Throwable) {
                thrown = t
            }
            assertTrue("expected TransportException.Offline, got $thrown", thrown is TransportException.Offline)
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    private class PassThroughCipher : SecretCipher {
        override fun encrypt(plain: ByteArray): ByteArray = plain.copyOf()
        override fun decrypt(cipher: ByteArray): ByteArray = cipher.copyOf()
    }

    private class StaticTokenSource(private var tok: String) : YandexTokenSource {
        override suspend fun accessToken(): String = tok
        override suspend fun refresh(): YandexToken = throw TransportException.Unauthorized("no refresh")
    }

    /** Minimal zero-dependency HTTP/1.1 loopback server for unit tests (avoids jdk.httpserver classpath issues). */
    private class TinyHttpServer(
        private val handler: (TinyRequest) -> TinyResponse,
    ) {
        data class TinyRequest(
            val method: String,
            val path: String,
            val rawQuery: String?,
            val headers: Map<String, String>,
            val body: ByteArray,
        )

        data class TinyResponse(
            val status: Int,
            val body: ByteArray = ByteArray(0),
            val headers: Map<String, String> = mapOf("Content-Type" to "application/json; charset=utf-8"),
        )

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
                    handler(TinyRequest(method, uri.path, uri.rawQuery, headers, body))
                }.getOrElse {
                    TinyResponse(500, """{"error":"${it.message}"}""".toByteArray(StandardCharsets.UTF_8))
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

        private fun writeResponse(out: OutputStream, resp: TinyResponse) {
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
            202 -> "Accepted"
            204 -> "No Content"
            400 -> "Bad Request"
            401 -> "Unauthorized"
            403 -> "Forbidden"
            404 -> "Not Found"
            409 -> "Conflict"
            429 -> "Too Many Requests"
            507 -> "Insufficient Storage"
            else -> "Status"
        }
    }

    private class FakeYandexServer(
        private val validToken: String,
        var asyncMoves: Boolean = false,
        var asyncDels: Boolean = false,
    ) {
        private data class Entry(
            val isDir: Boolean,
            val data: ByteArray = ByteArray(0),
            val md5: String = "",
            val sha256: String = "",
            val modIso: String = Instant.now().toString(),
            var revision: Long = 1L,
        )

        private val entries = ConcurrentHashMap<String, Entry>().apply {
            put("", Entry(isDir = true, revision = 1L))
        }
        private val pathsByKey = ConcurrentHashMap<String, String>().apply {
            put("", "")
        }
        private val uploads = ConcurrentHashMap<String, String>()
        private val downloads = ConcurrentHashMap<String, String>()
        private val ops = ConcurrentHashMap<String, MutableList<String>>()
        private val revSeq = AtomicLong(1L)
        private val opSeq = AtomicLong(0L)
        val uploadHrefCalls = AtomicInteger(0)
        val listCalls = AtomicInteger(0)
        val refreshCalls = AtomicInteger(0)
        private val devicePolls = AtomicInteger(0)
        val authLeakedPaths = mutableListOf<String>()

        @Volatile var failNextUploadWith429: Boolean = false
        @Volatile var failNextOp: Boolean = false
        @Volatile var nextStatus: Pair<Int, String>? = null
        @Volatile var nextRetryAfter: String? = null

        val server: TinyHttpServer = TinyHttpServer { req -> handle(req) }
        val baseUrl: String = "http://127.0.0.1:${server.port}"

        private fun handle(req: TinyHttpServer.TinyRequest): TinyHttpServer.TinyResponse {
            val query = parseQuery(req.rawQuery)
            return when {
                req.path.startsWith("/oauth/") -> handleOAuth(req)
                req.path.startsWith("/storage/") -> handleStorage(req)
                else -> handleDisk(req, query)
            }
        }

        private fun handleOAuth(req: TinyHttpServer.TinyRequest): TinyHttpServer.TinyResponse {
            val form = parseQuery(req.body.toString(StandardCharsets.UTF_8))
            return when (req.path) {
                "/oauth/device/code" -> jsonResp(
                    200,
                    """{"device_code":"dev-1","user_code":"ABCD-1234","verification_url":"https://oauth.yandex.ru/device","interval":1,"expires_in":300}""",
                )
                "/oauth/token" -> when (form["grant_type"]) {
                    "device_code" -> {
                        if (devicePolls.incrementAndGet() == 1) {
                            jsonResp(400, """{"error":"authorization_pending"}""")
                        } else {
                            jsonResp(200, """{"access_token":"expired-tok","refresh_token":"ref-1","token_type":"bearer","expires_in":3600}""")
                        }
                    }
                    "refresh_token" -> {
                        if (form["client_secret"] != "csec-test") {
                            jsonResp(401, """{"error":"invalid_client"}""")
                        } else {
                            refreshCalls.incrementAndGet()
                            jsonResp(200, """{"access_token":"fresh-tok","refresh_token":"ref-2","token_type":"bearer","expires_in":3600}""")
                        }
                    }
                    "authorization_code" -> {
                        if (form["code"] == "manual-code" && !form["code_verifier"].isNullOrBlank()) {
                            jsonResp(200, """{"access_token":"pkce-tok","refresh_token":"ref-pkce","token_type":"bearer","expires_in":3600}""")
                        } else {
                            jsonResp(400, """{"error":"invalid_grant"}""")
                        }
                    }
                    else -> jsonResp(400, """{"error":"unsupported_grant_type"}""")
                }
                else -> jsonResp(404, """{"error":"not_found"}""")
            }
        }

        private fun handleStorage(req: TinyHttpServer.TinyRequest): TinyHttpServer.TinyResponse {
            if (!req.headers["authorization"].isNullOrBlank()) {
                synchronized(authLeakedPaths) { authLeakedPaths.add(req.path) }
            }
            if (req.path.startsWith("/storage/upload/") && req.method == "PUT") {
                val id = req.path.removePrefix("/storage/upload/")
                val rel = uploads.remove(id) ?: return jsonResp(404, """{"error":"UploadExpired"}""")
                if (failNextUploadWith429) {
                    failNextUploadWith429 = false
                    return jsonResp(429, """{"error":"TooManyRequestsError"}""", mapOf("Retry-After" to "0"))
                }
                val data = req.body
                val key = TransportPath.pathKey(rel)
                entries[key] = Entry(
                    isDir = false,
                    data = data,
                    md5 = hexHash("MD5", data),
                    sha256 = hexHash("SHA-256", data),
                    modIso = Instant.now().toString(),
                    revision = revSeq.incrementAndGet(),
                )
                pathsByKey[key] = rel
                return jsonResp(201, "")
            }
            if (req.path.startsWith("/storage/download/") && req.method == "GET") {
                val id = req.path.removePrefix("/storage/download/")
                val rel = downloads.remove(id) ?: return jsonResp(404, "")
                val entry = entries[TransportPath.pathKey(rel)] ?: return jsonResp(404, "")
                return TinyHttpServer.TinyResponse(
                    status = 200,
                    body = entry.data,
                    headers = mapOf("Content-Type" to "application/octet-stream"),
                )
            }
            return jsonResp(404, "")
        }

        private fun handleDisk(req: TinyHttpServer.TinyRequest, query: Map<String, String>): TinyHttpServer.TinyResponse {
            val injected = nextStatus
            if (injected != null) {
                nextStatus = null
                val extra = nextRetryAfter?.let { mapOf("Retry-After" to it) } ?: emptyMap()
                nextRetryAfter = null
                return jsonResp(injected.first, injected.second, extra)
            }
            if (req.headers["authorization"] != "OAuth $validToken") {
                return jsonResp(401, """{"error":"UnauthorizedError","message":"bad token"}""")
            }
            return when {
                req.path == "/v1/disk" && req.method == "GET" ->
                    jsonResp(200, """{"total_space":10737418240,"used_space":2048}""")
                req.path == "/v1/disk/resources" && req.method == "PUT" -> {
                    val rel = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    val key = TransportPath.pathKey(rel)
                    val existing = entries[key]
                    if (existing != null) {
                        val code = if (existing.isDir) "DiskPathPointsToExistentDirectoryError" else "DiskResourceAlreadyExistsError"
                        return jsonResp(409, """{"error":"$code"}""")
                    }
                    val parent = parentOf(rel)
                    if (!entries.containsKey(TransportPath.pathKey(parent))) {
                        return jsonResp(409, """{"error":"DiskPathDoesntExistsError"}""")
                    }
                    entries[key] = Entry(isDir = true, revision = revSeq.incrementAndGet())
                    pathsByKey[key] = rel
                    jsonResp(201, "{}")
                }
                req.path == "/v1/disk/resources" && req.method == "GET" -> {
                    val rel = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    val key = TransportPath.pathKey(rel)
                    val entry = entries[key] ?: return jsonResp(404, """{"error":"DiskNotFoundError"}""")
                    val limit = query["limit"]?.toIntOrNull() ?: 20
                    val offset = query["offset"]?.toIntOrNull() ?: 0
                    val res = if (entry.isDir && limit > 0) {
                        listCalls.incrementAndGet()
                        val children = pathsByKey.entries
                            .filter { it.key.isNotEmpty() && it.key != key && TransportPath.pathKey(parentOf(it.value)) == key }
                            .sortedBy { it.key }
                        val total = children.size
                        val slice = children.drop(offset.coerceAtMost(total)).take(limit)
                        val items = slice.map { toResource(it.value, entries[it.key]!!) }
                        toResource(pathsByKey[key].orEmpty(), entry).copy(
                            embedded = YandexEmbeddedList(items = items, limit = limit, offset = offset, total = total),
                        )
                    } else {
                        toResource(pathsByKey[key].orEmpty(), entry)
                    }
                    jsonResp(200, Json.encodeToString(res))
                }
                req.path == "/v1/disk/resources/upload" && req.method == "GET" -> {
                    val rel = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    val id = uploadHrefCalls.incrementAndGet().toString()
                    uploads[id] = rel
                    jsonResp(200, """{"href":"$baseUrl/storage/upload/$id","method":"PUT","templated":false}""")
                }
                req.path == "/v1/disk/resources/download" && req.method == "GET" -> {
                    val rel = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    if (!entries.containsKey(TransportPath.pathKey(rel))) {
                        return jsonResp(404, """{"error":"DiskNotFoundError"}""")
                    }
                    val id = revSeq.incrementAndGet().toString()
                    downloads[id] = rel
                    jsonResp(200, """{"href":"$baseUrl/storage/download/$id","method":"GET","templated":false}""")
                }
                req.path == "/v1/disk/resources/move" && req.method == "POST" -> {
                    val src = stripApp(query["from"].orEmpty()) ?: return jsonResp(400, "{}")
                    val dst = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    val srcKey = TransportPath.pathKey(src)
                    val dstKey = TransportPath.pathKey(dst)
                    val entry = entries[srcKey] ?: return jsonResp(404, """{"error":"DiskNotFoundError"}""")
                    if (asyncMoves) {
                        val opId = "mv-${opSeq.incrementAndGet()}"
                        if (failNextOp) {
                            failNextOp = false
                            ops[opId] = mutableListOf("in-progress", "failed")
                        } else {
                            ops[opId] = mutableListOf("in-progress", "success")
                            entries.remove(srcKey)
                            pathsByKey.remove(srcKey)
                            entry.revision = revSeq.incrementAndGet()
                            entries[dstKey] = entry
                            pathsByKey[dstKey] = dst
                        }
                        jsonResp(202, """{"href":"$baseUrl/v1/disk/operations/$opId","method":"GET","templated":false}""")
                    } else {
                        entries.remove(srcKey)
                        pathsByKey.remove(srcKey)
                        entry.revision = revSeq.incrementAndGet()
                        entries[dstKey] = entry
                        pathsByKey[dstKey] = dst
                        jsonResp(201, "{}")
                    }
                }
                req.path == "/v1/disk/resources" && req.method == "DELETE" -> {
                    val rel = stripApp(query["path"].orEmpty()) ?: return jsonResp(400, "{}")
                    val key = TransportPath.pathKey(rel)
                    if (!entries.containsKey(key)) return jsonResp(404, """{"error":"DiskNotFoundError"}""")
                    entries.remove(key)
                    pathsByKey.remove(key)
                    if (asyncDels) {
                        val opId = "del-${opSeq.incrementAndGet()}"
                        ops[opId] = mutableListOf("in-progress", "success")
                        jsonResp(202, """{"href":"$baseUrl/v1/disk/operations/$opId","method":"GET","templated":false}""")
                    } else {
                        TinyHttpServer.TinyResponse(204)
                    }
                }
                req.path.startsWith("/v1/disk/operations/") && req.method == "GET" -> {
                    val opId = req.path.removePrefix("/v1/disk/operations/")
                    val queue = ops[opId]
                    val status = if (queue != null && queue.isNotEmpty()) queue.removeAt(0) else "success"
                    jsonResp(200, """{"status":"$status"}""")
                }
                else -> jsonResp(404, """{"error":"DiskNotFoundError"}""")
            }
        }

        private fun toResource(rel: String, e: Entry): YandexResource {
            val name = if (rel.isEmpty()) "" else rel.substringAfterLast('/')
            return YandexResource(
                name = name,
                path = "app:/$rel",
                type = if (e.isDir) "dir" else "file",
                size = if (e.isDir) null else e.data.size.toLong(),
                md5 = e.md5,
                sha256 = e.sha256,
                modified = e.modIso,
                revision = e.revision,
            )
        }

        private fun stripApp(raw: String): String? {
            if (!raw.startsWith("app:/")) return null
            val rel = raw.removePrefix("app:/")
            return if (rel.isEmpty()) "" else runCatching { TransportPath.cleanRelPath(rel) }.getOrNull()
        }

        private fun parentOf(rel: String): String {
            val idx = rel.lastIndexOf('/')
            return if (idx < 0) "" else rel.substring(0, idx)
        }

        private fun parseQuery(raw: String?): Map<String, String> {
            if (raw.isNullOrBlank()) return emptyMap()
            return raw.split('&').mapNotNull { pair ->
                val idx = pair.indexOf('=')
                if (idx <= 0) null else {
                    URLDecoder.decode(pair.substring(0, idx), StandardCharsets.UTF_8.name()) to
                        URLDecoder.decode(pair.substring(idx + 1), StandardCharsets.UTF_8.name())
                }
            }.toMap()
        }

        private fun jsonResp(
            status: Int,
            body: String,
            extraHeaders: Map<String, String> = emptyMap(),
        ): TinyHttpServer.TinyResponse {
            val headers = linkedMapOf("Content-Type" to "application/json; charset=utf-8")
            headers.putAll(extraHeaders)
            return TinyHttpServer.TinyResponse(status, body.toByteArray(StandardCharsets.UTF_8), headers)
        }

        private fun hexHash(algo: String, bytes: ByteArray): String =
            MessageDigest.getInstance(algo).digest(bytes).joinToString("") { "%02x".format(it) }
    }
}
