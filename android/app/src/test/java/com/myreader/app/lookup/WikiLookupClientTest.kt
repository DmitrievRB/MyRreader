package com.myreader.app.lookup

import com.myreader.app.data.model.WordLookupException
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.InetAddress
import java.net.ServerSocket
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.time.Instant
import java.util.Locale
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference

class WikiLookupClientTest {

    private data class RecordedRequest(
        val path: String,
        val rawQuery: String,
        val headers: Map<String, String>,
    )

    private data class FakeResponse(
        val status: Int,
        val body: String,
    )

    private class LocalHttpServer(
        private val handler: (RecordedRequest) -> FakeResponse,
    ) {
        private val serverSocket = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        private val executor = Executors.newCachedThreadPool()
        private val closed = AtomicBoolean(false)

        val baseUrl: String = "http://127.0.0.1:${serverSocket.localPort}"

        init {
            executor.submit {
                while (!closed.get()) {
                    val socket = runCatching { serverSocket.accept() }.getOrNull() ?: break
                    executor.submit {
                        socket.use { s ->
                            val reader = BufferedReader(InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8))
                            val requestLine = reader.readLine() ?: return@use
                            val target = requestLine.split(" ").getOrNull(1) ?: "/"
                            val headers = linkedMapOf<String, String>()
                            while (true) {
                                val line = reader.readLine() ?: break
                                if (line.isEmpty()) break
                                val idx = line.indexOf(':')
                                if (idx > 0) {
                                    headers[line.substring(0, idx).trim().lowercase(Locale.ROOT)] =
                                        line.substring(idx + 1).trim()
                                }
                            }
                            val uri = URI("http://localhost$target")
                            val resp = handler(
                                RecordedRequest(
                                    path = uri.path ?: "/",
                                    rawQuery = uri.rawQuery.orEmpty(),
                                    headers = headers,
                                )
                            )
                            val bodyBytes = resp.body.toByteArray(StandardCharsets.UTF_8)
                            val headerText = buildString {
                                append("HTTP/1.1 ${resp.status} ${statusText(resp.status)}\r\n")
                                append("Content-Type: application/json; charset=utf-8\r\n")
                                append("Content-Length: ${bodyBytes.size}\r\n")
                                append("Connection: close\r\n")
                                append("\r\n")
                            }
                            val out = s.getOutputStream()
                            out.write(headerText.toByteArray(StandardCharsets.US_ASCII))
                            out.write(bodyBytes)
                            out.flush()
                        }
                    }
                }
            }
        }

        fun stop() {
            if (closed.compareAndSet(false, true)) {
                runCatching { serverSocket.close() }
                executor.shutdownNow()
            }
        }

        private fun statusText(code: Int): String = when (code) {
            200 -> "OK"
            404 -> "Not Found"
            502 -> "Bad Gateway"
            else -> "Status"
        }
    }

    private val servers = mutableListOf<LocalHttpServer>()

    @After
    fun tearDown() {
        servers.forEach { it.stop() }
        servers.clear()
    }

    private fun startServer(handler: (RecordedRequest) -> FakeResponse): String {
        val srv = LocalHttpServer(handler)
        servers.add(srv)
        return srv.baseUrl
    }

    private class InMemoryCacheStore : WordLookupCacheStore {
        private val map = linkedMapOf<String, WordLookupResult>()

        override suspend fun get(queryNorm: String): WordLookupResult? {
            return map[queryNorm]?.copy(query = queryNorm, fromCache = true)
        }

        override suspend fun save(queryNorm: String, result: WordLookupResult) {
            map[queryNorm] = result.copy()
        }
    }

    private fun queryParams(rawQuery: String): Map<String, String> {
        if (rawQuery.isEmpty()) return emptyMap()
        return rawQuery.split("&").mapNotNull { part ->
            val idx = part.indexOf('=')
            if (idx <= 0) null
            else {
                val k = URLDecoder.decode(part.substring(0, idx), StandardCharsets.UTF_8.name())
                val v = URLDecoder.decode(part.substring(idx + 1), StandardCharsets.UTF_8.name())
                k to v
            }
        }.toMap()
    }

    @Test
    fun `normalizeQuery trims punctuation collapses spaces and validates length`() {
        assertEquals(
            "Детерминизм, научный",
            WikiLookupClient.normalizeQuery("  «Детерминизм,\n  научный!»  "),
        )
        assertEquals(
            "а".repeat(WikiLookupClient.MAX_QUERY_CODEPOINTS),
            WikiLookupClient.normalizeQuery("а".repeat(WikiLookupClient.MAX_QUERY_CODEPOINTS)),
        )

        try {
            WikiLookupClient.normalizeQuery("   «...»  ")
            fail("Expected EmptyQuery")
        } catch (_: WordLookupException.EmptyQuery) {
            // expected
        }

        try {
            WikiLookupClient.normalizeQuery("а".repeat(WikiLookupClient.MAX_QUERY_CODEPOINTS + 1))
            fail("Expected QueryTooLong")
        } catch (_: WordLookupException.QueryTooLong) {
            // expected
        }
    }

    @Test
    fun `isLatinOnly distinguishes latin from cyrillic and digits`() {
        assertTrue(WikiLookupClient.isLatinOnly("determinism"))
        assertTrue(WikiLookupClient.isLatinOnly("quantum mechanics"))
        assertFalse(WikiLookupClient.isLatinOnly("Детерминизм"))
        assertFalse(WikiLookupClient.isLatinOnly("determinism тест"))
        assertFalse(WikiLookupClient.isLatinOnly("12345"))
    }

    @Test
    fun `lookup standard direct hit sends User-Agent and caches by lowercase key`() = runTest {
        val hits = AtomicInteger(0)
        val observedUa = AtomicReference<String>("")
        val ruUrl = startServer { req ->
            hits.incrementAndGet()
            observedUa.set(req.headers["user-agent"].orEmpty())
            if (req.path == "/api/rest_v1/page/summary/Детерминизм") {
                FakeResponse(
                    200,
                    """
                    {
                      "type": "standard",
                      "title": "Детерминизм",
                      "description": "доктрина о всеобщей причинности",
                      "extract": "Детерминизм — философская концепция о взаимосвязи явлений.",
                      "content_urls": {
                        "desktop": {
                          "page": "https://ru.wikipedia.org/wiki/%D0%94%D0%B5%D1%82%D0%B5%D1%80%D0%BC%D0%B8%D0%BD%D0%B8%D0%B7%D0%BC"
                        }
                      }
                    }
                    """.trimIndent(),
                )
            } else {
                FakeResponse(404, """{"title":"Not found"}""")
            }
        }

        val now = Instant.parse("2026-12-31T10:00:00Z")
        val cache = InMemoryCacheStore()
        val client = WikiLookupClient(
            cacheStore = cache,
            ruBaseUrl = ruUrl,
            enBaseUrl = ruUrl,
            nowProvider = { now },
        )

        val first = client.lookup("«Детерминизм»")
        assertFalse(first.fromCache)
        assertEquals("Детерминизм", first.query)
        assertEquals(WordLookupType.STANDARD, first.type)
        assertEquals("Детерминизм", first.title)
        assertEquals("доктрина о всеобщей причинности", first.description)
        assertEquals("ru.wikipedia.org", first.source)
        assertEquals("2026-12-31T10:00:00Z", first.cachedAt)
        assertEquals(WikiLookupClient.DEFAULT_USER_AGENT, observedUa.get())
        assertEquals(1, hits.get())

        val second = client.lookup("детерминизм")
        assertTrue(second.fromCache)
        assertEquals("детерминизм", second.query)
        assertEquals("Детерминизм", second.title)
        assertEquals(1, hits.get())
    }

    @Test
    fun `lookup disambiguation returns disambiguation type and fallback wiki url`() = runTest {
        val ruUrl = startServer {
            FakeResponse(
                200,
                """
                {
                  "type": "disambiguation",
                  "title": "Ключ",
                  "description": "страница значений в проекте Викимедиа",
                  "extract": "Ключ может означать:"
                }
                """.trimIndent(),
            )
        }

        val client = WikiLookupClient(ruBaseUrl = ruUrl, enBaseUrl = ruUrl)
        val res = client.lookup("Ключ")

        assertEquals(WordLookupType.DISAMBIGUATION, res.type)
        assertEquals("Ключ", res.title)
        assertEquals("$ruUrl/wiki/%D0%9A%D0%BB%D1%8E%D1%87", res.url)
    }

    @Test
    fun `lookup latin query resolves en langlink then ru summary`() = runTest {
        val enUrl = startServer { req ->
            val params = queryParams(req.rawQuery)
            if (req.path == "/w/api.php" &&
                params["prop"] == "langlinks" &&
                params["titles"] == "determinism"
            ) {
                FakeResponse(
                    200,
                    """
                    {
                      "query": {
                        "pages": {
                          "123": {
                            "langlinks": [
                              {"lang": "ru", "*": "Детерминизм"}
                            ]
                          }
                        }
                      }
                    }
                    """.trimIndent(),
                )
            } else {
                FakeResponse(404, "{}")
            }
        }
        val ruUrl = startServer { req ->
            if (req.path == "/api/rest_v1/page/summary/Детерминизм") {
                FakeResponse(
                    200,
                    """
                    {
                      "type": "standard",
                      "title": "Детерминизм",
                      "description": "доктрина о всеобщей причинности",
                      "extract": "Детерминизм — философская концепция."
                    }
                    """.trimIndent(),
                )
            } else {
                FakeResponse(404, "{}")
            }
        }

        val client = WikiLookupClient(ruBaseUrl = ruUrl, enBaseUrl = enUrl)
        val res = client.lookup("determinism")

        assertEquals("determinism", res.query)
        assertEquals("Детерминизм", res.title)
        assertEquals(WordLookupType.STANDARD, res.type)
    }

    @Test
    fun `lookup inflected word falls back to ru list=search`() = runTest {
        val ruUrl = startServer { req ->
            val params = queryParams(req.rawQuery)
            when (req.path) {
                "/api/rest_v1/page/summary/детерминизма" -> FakeResponse(404, "{}")
                "/w/api.php" -> {
                    if (params["list"] == "search" && params["srsearch"] == "детерминизма") {
                        FakeResponse(
                            200,
                            """{"query":{"search":[{"title":"Детерминизм"}]}}""",
                        )
                    } else {
                        FakeResponse(404, "{}")
                    }
                }
                "/api/rest_v1/page/summary/Детерминизм" -> FakeResponse(
                    200,
                    """
                    {
                      "type": "standard",
                      "title": "Детерминизм",
                      "extract": "Детерминизм — учение о причинности."
                    }
                    """.trimIndent(),
                )
                else -> FakeResponse(404, "{}")
            }
        }

        val client = WikiLookupClient(ruBaseUrl = ruUrl, enBaseUrl = ruUrl)
        val res = client.lookup("детерминизма")

        assertEquals("Детерминизм", res.title)
        assertEquals(WordLookupType.STANDARD, res.type)
        assertTrue(res.url.isNotEmpty())
    }

    @Test
    fun `lookup not found returns not_found and skips caching`() = runTest {
        val ruUrl = startServer { req ->
            if (req.path == "/w/api.php") {
                FakeResponse(200, """{"query":{"search":[]}}""")
            } else {
                FakeResponse(404, "{}")
            }
        }

        val cache = InMemoryCacheStore()
        val client = WikiLookupClient(cacheStore = cache, ruBaseUrl = ruUrl, enBaseUrl = ruUrl)
        val res = client.lookup("несуществующееслово12345")

        assertEquals(WordLookupType.NOT_FOUND, res.type)
        assertEquals("ru.wikipedia.org", res.source)
        assertNull(cache.get("несуществующееслово12345"))
    }

    @Test
    fun `lookup network error throws without cache and returns stale cache when expired`() = runTest {
        val ruUrl = startServer {
            FakeResponse(502, "upstream down")
        }
        val now = Instant.parse("2026-12-31T10:00:00Z")

        val noCacheClient = WikiLookupClient(
            cacheStore = null,
            ruBaseUrl = ruUrl,
            enBaseUrl = ruUrl,
            nowProvider = { now },
        )
        try {
            noCacheClient.lookup("детерминизм")
            fail("Expected NetworkFailure")
        } catch (_: WordLookupException.NetworkFailure) {
            // expected
        }

        val cache = InMemoryCacheStore()
        cache.save(
            "детерминизм",
            WordLookupResult(
                query = "детерминизм",
                title = "Детерминизм",
                extract = "Старое определение из кэша.",
                type = WordLookupType.STANDARD,
                source = "ru.wikipedia.org",
                cachedAt = "2026-11-01T10:00:00Z", // > 30 days old
            ),
        )
        val cachedClient = WikiLookupClient(
            cacheStore = cache,
            ruBaseUrl = ruUrl,
            enBaseUrl = ruUrl,
            nowProvider = { now },
        )

        val stale = cachedClient.lookup("Детерминизм")
        assertTrue(stale.fromCache)
        assertEquals("Детерминизм", stale.query)
        assertEquals("Старое определение из кэша.", stale.extract)
    }

    @Test
    fun `lookup refreshes expired cache when network succeeds`() = runTest {
        val ruUrl = startServer {
            FakeResponse(
                200,
                """
                {
                  "type": "standard",
                  "title": "Детерминизм",
                  "extract": "Свежее определение из сети."
                }
                """.trimIndent(),
            )
        }
        val now = Instant.parse("2026-12-31T10:00:00Z")
        val cache = InMemoryCacheStore()
        cache.save(
            "детерминизм",
            WordLookupResult(
                query = "детерминизм",
                title = "Детерминизм",
                extract = "Устаревшее определение.",
                type = WordLookupType.STANDARD,
                source = "ru.wikipedia.org",
                cachedAt = "2026-11-01T10:00:00Z", // > 30 days old
            ),
        )

        val client = WikiLookupClient(
            cacheStore = cache,
            ruBaseUrl = ruUrl,
            enBaseUrl = ruUrl,
            nowProvider = { now },
        )
        val refreshed = client.lookup("Детерминизм")

        assertFalse(refreshed.fromCache)
        assertEquals("Свежее определение из сети.", refreshed.extract)
        assertEquals("2026-12-31T10:00:00Z", refreshed.cachedAt)
        assertEquals("Свежее определение из сети.", cache.get("детерминизм")?.extract)
    }
}
