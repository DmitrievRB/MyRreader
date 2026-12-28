package com.myreader.app.sync.direct

import com.myreader.app.sync.transport.InMemoryTransport
import com.myreader.app.sync.transport.PutOptions
import com.myreader.app.sync.transport.SyncTransportContractTest
import com.myreader.app.sync.transport.TransportException
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.BufferedInputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.X509Certificate
import java.util.Locale
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket

class DirectLanTransportTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private lateinit var serverSocket: ServerSocket
    private lateinit var sslContext: SSLContext
    private lateinit var executor: ExecutorService
    private val running = AtomicBoolean(false)
    private var port: Int = 0
    private lateinit var certFp: String
    private var activeTransport = InMemoryTransport()
    private val expectedSecret = "test-shared-secret-32bytes"
    private val notifyHits = AtomicInteger(0)
    private var forcedStatusCode: Int? = null

    @Before
    fun setUp() {
        val ksFile = File(tempFolder.root, "test-server.p12")
        val keytool = File(
            System.getProperty("java.home"),
            "bin/keytool" + if (System.getProperty("os.name").orEmpty().lowercase().contains("win")) ".exe" else "",
        )
        val proc = ProcessBuilder(
            keytool.absolutePath,
            "-genkeypair",
            "-alias", "directsync",
            "-keyalg", "EC",
            "-groupname", "secp256r1",
            "-sigalg", "SHA256withECDSA",
            "-dname", "CN=Istochnik Test Hub",
            "-validity", "365",
            "-keystore", ksFile.absolutePath,
            "-storetype", "PKCS12",
            "-storepass", "changeit",
            "-keypass", "changeit",
        ).redirectErrorStream(true).start()
        val exit = proc.waitFor()
        require(exit == 0) { "keytool failed ($exit): ${proc.inputStream.bufferedReader().readText()}" }

        val ks = KeyStore.getInstance("PKCS12")
        FileInputStream(ksFile).use { ks.load(it, "changeit".toCharArray()) }
        val cert = ks.getCertificate("directsync") as X509Certificate
        certFp = PinnedTlsClient.computeCertFingerprint(cert)

        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm())
        kmf.init(ks, "changeit".toCharArray())
        sslContext = SSLContext.getInstance("TLS")
        sslContext.init(kmf.keyManagers, null, null)

        serverSocket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        port = serverSocket.localPort
        running.set(true)
        executor = Executors.newCachedThreadPool()
        executor.submit {
            while (running.get()) {
                val rawClient = runCatching { serverSocket.accept() }.getOrNull() ?: break
                executor.submit {
                    val sslSock = runCatching {
                        (sslContext.socketFactory.createSocket(
                            rawClient,
                            "127.0.0.1",
                            rawClient.port,
                            true,
                        ) as SSLSocket).apply {
                            useClientMode = false
                        }
                    }.onFailure {
                        runCatching { rawClient.close() }
                    }.getOrNull() ?: return@submit
                    handleClient(sslSock)
                }
            }
        }
    }

    @After
    fun tearDown() {
        running.set(false)
        runCatching { serverSocket.close() }
        if (::executor.isInitialized) {
            executor.shutdownNow()
        }
    }

    @Test
    fun `direct lan transport passes full contract suite over pinned TLS`() = runTest {
        SyncTransportContractTest().runContractSuite {
            activeTransport = InMemoryTransport()
            DirectLanTransport(
                configProvider = {
                    DirectConnectionConfig(
                        host = "127.0.0.1",
                        port = port,
                        deviceId = "pc-test-1",
                        deviceName = "Test PC",
                        certFp = certFp,
                        sharedSecret = expectedSecret,
                    )
                },
                connectTimeoutMs = 1_500,
                readTimeoutMs = 1_500,
            )
        }
    }

    @Test
    fun `pinned tls rejects mismatched certificate fingerprint`() = runTest {
        val badTransport = DirectLanTransport(
            configProvider = {
                DirectConnectionConfig(
                    host = "127.0.0.1",
                    port = port,
                    deviceId = "pc-test-1",
                    deviceName = "Test PC",
                    certFp = "0".repeat(64),
                    sharedSecret = expectedSecret,
                )
            },
            connectTimeoutMs = 1_500,
            readTimeoutMs = 1_500,
        )
        val err = runCatching { badTransport.ping() }.exceptionOrNull()
        assertTrue("Expected Unauthorized/TLS mismatch error, got $err", err is TransportException.Unauthorized)
    }

    @Test
    fun `pairWithQr, pairWithCode, notifySyncFinished and HTTP error mapping work`() = runTest {
        var savedCfg: DirectConnectionConfig? = null
        val t = DirectLanTransport(
            configProvider = { savedCfg },
            onConfigUpdated = { savedCfg = it },
            connectTimeoutMs = 1_500,
            readTimeoutMs = 1_500,
        )

        val tofu = PinnedTlsClient.probeServerTls("127.0.0.1", port, timeoutMs = 1_500)
        assertEquals(certFp, tofu.certFp)
        assertEquals(PinnedTlsClient.formatSas(certFp), tofu.sas)

        val qrCfg = t.pairWithQr(
            qr = DirectPairingQrPayload(
                v = 1,
                ip = "127.0.0.1",
                port = port,
                pairToken = "qr-token-123",
                deviceId = "pc-test-1",
                deviceName = "Test PC",
                certFp = certFp,
            ),
            clientDeviceId = "android-1",
            clientName = "Pixel",
        )
        assertEquals(expectedSecret, qrCfg.sharedSecret)
        assertEquals(qrCfg, savedCfg)

        val codeCfg = t.pairWithCode(
            host = "127.0.0.1",
            port = port,
            code = "123456",
            expectedCertFp = tofu.certFp,
            clientDeviceId = "android-1",
            clientName = "Pixel",
        )
        assertEquals(expectedSecret, codeCfg.sharedSecret)

        t.notifySyncFinished()
        assertEquals(1, notifyHits.get())

        val errorCases = listOf(
            400 to TransportException.InvalidPath::class,
            401 to TransportException.Unauthorized::class,
            403 to TransportException.Forbidden::class,
            404 to TransportException.NotFound::class,
            409 to TransportException.Conflict::class,
            429 to TransportException.RateLimited::class,
            507 to TransportException.QuotaExceeded::class,
        )
        for ((status, expectedClass) in errorCases) {
            forcedStatusCode = status
            val actual = runCatching { t.ping() }.exceptionOrNull()
            assertTrue("Expected $expectedClass for HTTP $status, got $actual", expectedClass.isInstance(actual))
        }
    }

    @Test
    fun `parsePairingQr validates required fields`() {
        val valid = """{"v":1,"ip":"192.168.1.42","port":48731,"pairToken":"abc","deviceId":"pc-1","deviceName":"PC","certFp":"${"a".repeat(64)}"}"""
        val parsed = parsePairingQr(valid)
        assertNotNull(parsed)
        assertEquals("192.168.1.42", parsed!!.ip)

        assertNull(parsePairingQr("https://example.com"))
        assertNull(parsePairingQr("""{"v":2,"ip":"192.168.1.42","port":48731,"pairToken":"abc","certFp":"aaa"}"""))
        assertNull(parsePairingQr("""{"v":1,"ip":"","port":48731,"pairToken":"abc","certFp":"aaa"}"""))
    }

    private fun handleClient(socket: SSLSocket) {
        socket.use { sock ->
            runCatching {
                sock.soTimeout = 3_000
                sock.startHandshake()
                val input = BufferedInputStream(sock.inputStream)
                val output = sock.outputStream

                val requestLine = readLineCRLF(input) ?: return
                val parts = requestLine.split(" ")
                if (parts.size < 2) return
                val method = parts[0].uppercase(Locale.ROOT)
                val target = parts[1]
                val qIdx = target.indexOf('?')
                val path = if (qIdx >= 0) target.substring(0, qIdx) else target
                val rawQuery = if (qIdx >= 0) target.substring(qIdx + 1) else ""

                val headers = linkedMapOf<String, String>()
                while (true) {
                    val line = readLineCRLF(input) ?: break
                    if (line.isEmpty()) break
                    val colon = line.indexOf(':')
                    if (colon > 0) {
                        headers[line.substring(0, colon).trim().lowercase(Locale.ROOT)] =
                            line.substring(colon + 1).trim()
                    }
                }

                val contentLen = headers["content-length"]?.toIntOrNull() ?: 0
                val body = if (contentLen > 0) readExact(input, contentLen) else ByteArray(0)

                dispatch(method, path, rawQuery, headers, body, output)
            }.onFailure { err ->
                System.err.println("[DirectLanTestServer] ${err.javaClass.name}: ${err.message}")
            }
        }
    }

    private fun dispatch(
        method: String,
        path: String,
        rawQuery: String,
        headers: Map<String, String>,
        body: ByteArray,
        out: OutputStream,
    ) {
        if (path == "${DirectLanTransport.API_PREFIX}/pair") {
            val req = json.decodeFromString(DirectPairExchangeRequest.serializer(), body.toString(StandardCharsets.UTF_8))
            if (req.pairToken == "qr-token-123" || req.code == "123456") {
                val resp = DirectPairExchangeResponse(
                    sharedSecret = expectedSecret,
                    deviceId = "pc-test-1",
                    deviceName = "Test PC",
                    certFp = certFp,
                    sas = PinnedTlsClient.formatSas(certFp),
                )
                sendJson(out, 200, json.encodeToString(DirectPairExchangeResponse.serializer(), resp))
            } else {
                sendJson(out, 401, json.encodeToString(DirectApiErrorBody.serializer(), DirectApiErrorBody("invalid", "unauthorized")))
            }
            return
        }

        val forced = forcedStatusCode
        if (forced != null) {
            forcedStatusCode = null
            sendJson(out, forced, json.encodeToString(DirectApiErrorBody.serializer(), DirectApiErrorBody("forced", "err")))
            return
        }

        if (headers["authorization"].orEmpty() != "Bearer $expectedSecret") {
            sendJson(out, 401, json.encodeToString(DirectApiErrorBody.serializer(), DirectApiErrorBody("unauthorized", "unauthorized")))
            return
        }

        when (path) {
            "${DirectLanTransport.API_PREFIX}/ping" -> {
                val quota = runBlocking { activeTransport.ping() }
                val resp = DirectPingResponse(
                    protocolVersion = 1,
                    deviceId = "pc-test-1",
                    deviceName = "Test PC",
                    usedBytes = quota.usedBytes,
                    totalBytes = quota.totalBytes,
                    freeBytes = (quota.totalBytes - quota.usedBytes).coerceAtLeast(0L),
                    quotaKnown = quota.known,
                )
                sendJson(out, 200, json.encodeToString(DirectPingResponse.serializer(), resp))
            }

            "${DirectLanTransport.API_PREFIX}/dir" -> {
                val dirPath = queryParam(rawQuery, "path")
                runCatching { runBlocking { activeTransport.ensureDir(dirPath) } }
                    .onSuccess { sendJson(out, 200, """{"ok":true}""") }
                    .onFailure { sendTransportErr(out, it) }
            }

            "${DirectLanTransport.API_PREFIX}/list" -> {
                val dir = queryParam(rawQuery, "dir")
                runCatching { runBlocking { activeTransport.list(dir) } }
                    .onSuccess { items ->
                        val dtos = items.map {
                            DirectRemoteFileDto(
                                path = it.path,
                                name = it.name,
                                size = it.size,
                                md5 = it.md5,
                                sha256 = it.sha256,
                                modTimeMs = it.modTimeMs,
                                etag = it.etag,
                                isDir = it.isDir,
                            )
                        }
                        sendJson(out, 200, json.encodeToString(DirectListResponse.serializer(), DirectListResponse(dtos)))
                    }
                    .onFailure { sendTransportErr(out, it) }
            }

            "${DirectLanTransport.API_PREFIX}/stat" -> {
                val p = queryParam(rawQuery, "path")
                runCatching { runBlocking { activeTransport.stat(p) } }
                    .onSuccess {
                        val dto = DirectRemoteFileDto(
                            path = it.path,
                            name = it.name,
                            size = it.size,
                            md5 = it.md5,
                            sha256 = it.sha256,
                            modTimeMs = it.modTimeMs,
                            etag = it.etag,
                            isDir = it.isDir,
                        )
                        sendJson(out, 200, json.encodeToString(DirectRemoteFileDto.serializer(), dto))
                    }
                    .onFailure { sendTransportErr(out, it) }
            }

            "${DirectLanTransport.API_PREFIX}/file" -> {
                val p = queryParam(rawQuery, "path")
                when (method) {
                    "GET" -> {
                        runCatching {
                            runBlocking {
                                activeTransport.open(p) { input, meta -> input.readBytes() to meta }
                            }
                        }.onSuccess { (bytes, meta) ->
                            val extra = linkedMapOf<String, String>()
                            if (meta.etag.isNotBlank()) extra["ETag"] = meta.etag
                            if (meta.md5.isNotBlank()) extra["X-File-MD5"] = meta.md5
                            if (meta.sha256.isNotBlank()) extra["X-File-SHA256"] = meta.sha256
                            extra["X-File-ModTime"] = meta.modTimeMs.toString()
                            sendResponse(out, 200, "application/octet-stream", bytes, extra)
                        }.onFailure { sendTransportErr(out, it) }
                    }
                    "PUT" -> {
                        val ifMatch = headers["if-match"].orEmpty()
                        runCatching {
                            runBlocking {
                                activeTransport.put(
                                    relPath = p,
                                    size = body.size.toLong(),
                                    options = PutOptions(ifMatchETag = ifMatch),
                                ) { ByteArrayInputStream(body) }
                            }
                        }.onSuccess { rf ->
                            val sha = MessageDigest.getInstance("SHA-256").digest(body).joinToString("") { "%02x".format(it) }
                            val dto = DirectRemoteFileDto(
                                path = rf.path,
                                name = rf.name,
                                size = rf.size,
                                md5 = rf.md5,
                                sha256 = sha,
                                modTimeMs = rf.modTimeMs,
                                etag = rf.etag,
                                isDir = false,
                            )
                            sendJson(out, 200, json.encodeToString(DirectRemoteFileDto.serializer(), dto))
                        }.onFailure { sendTransportErr(out, it) }
                    }
                    "DELETE" -> {
                        runCatching { runBlocking { activeTransport.delete(p) } }
                            .onSuccess { sendJson(out, 200, """{"ok":true}""") }
                            .onFailure { sendTransportErr(out, it) }
                    }
                    else -> sendJson(out, 405, """{"error":"method not allowed"}""")
                }
            }

            "${DirectLanTransport.API_PREFIX}/move" -> {
                val req = json.decodeFromString(DirectMoveRequest.serializer(), body.toString(StandardCharsets.UTF_8))
                runCatching { runBlocking { activeTransport.move(req.from, req.to) } }
                    .onSuccess { sendJson(out, 200, """{"ok":true}""") }
                    .onFailure { sendTransportErr(out, it) }
            }

            "${DirectLanTransport.API_PREFIX}/notify" -> {
                notifyHits.incrementAndGet()
                sendJson(out, 200, """{"ok":true}""")
            }

            else -> sendJson(out, 404, """{"error":"not found"}""")
        }
    }

    private fun sendTransportErr(out: OutputStream, err: Throwable) {
        val code = when (err) {
            is TransportException.InvalidPath -> 400
            is TransportException.Unauthorized -> 401
            is TransportException.Forbidden -> 403
            is TransportException.NotFound -> 404
            is TransportException.Conflict -> 409
            is TransportException.RateLimited -> 429
            is TransportException.QuotaExceeded -> 507
            else -> 500
        }
        sendJson(out, code, json.encodeToString(DirectApiErrorBody.serializer(), DirectApiErrorBody(err.message.orEmpty(), "error")))
    }

    private fun sendJson(out: OutputStream, status: Int, body: String) {
        sendResponse(out, status, "application/json; charset=utf-8", body.toByteArray(StandardCharsets.UTF_8))
    }

    private fun sendResponse(
        out: OutputStream,
        status: Int,
        contentType: String,
        body: ByteArray,
        extraHeaders: Map<String, String> = emptyMap(),
    ) {
        val header = buildString {
            append("HTTP/1.1 ").append(status).append(" OK\r\n")
            append("Content-Type: ").append(contentType).append("\r\n")
            append("Content-Length: ").append(body.size).append("\r\n")
            append("Connection: close\r\n")
            for ((k, v) in extraHeaders) {
                append(k).append(": ").append(v).append("\r\n")
            }
            append("\r\n")
        }
        out.write(header.toByteArray(StandardCharsets.ISO_8859_1))
        out.write(body)
        out.flush()
    }

    private fun readLineCRLF(input: InputStream): String? {
        val buf = ByteArrayOutputStream()
        var prev = -1
        while (true) {
            val b = input.read()
            if (b < 0) return if (buf.size() == 0) null else buf.toString(StandardCharsets.ISO_8859_1.name())
            if (b == '\n'.code) {
                val raw = buf.toByteArray()
                val len = if (prev == '\r'.code && raw.isNotEmpty()) raw.size - 1 else raw.size
                return String(raw, 0, len, StandardCharsets.ISO_8859_1)
            }
            buf.write(b)
            prev = b
        }
    }

    private fun readExact(input: InputStream, count: Int): ByteArray {
        val out = ByteArray(count)
        var off = 0
        while (off < count) {
            val r = input.read(out, off, count - off)
            if (r < 0) break
            off += r
        }
        return if (off == count) out else out.copyOf(off)
    }

    private fun queryParam(rawQuery: String, key: String): String {
        if (rawQuery.isEmpty()) return ""
        for (pair in rawQuery.split("&")) {
            val idx = pair.indexOf('=')
            if (idx <= 0) continue
            val k = URLDecoder.decode(pair.substring(0, idx), "UTF-8")
            if (k == key) {
                return URLDecoder.decode(pair.substring(idx + 1), "UTF-8")
            }
        }
        return ""
    }
}
