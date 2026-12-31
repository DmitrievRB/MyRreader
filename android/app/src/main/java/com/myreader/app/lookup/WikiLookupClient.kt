package com.myreader.app.lookup

import com.myreader.app.data.model.WordLookupException
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.time.Duration
import java.time.Instant
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale

/**
 * Resolves selected words/phrases against Russian Wikipedia with:
 * 1) Local Room cache (30-day TTL + stale offline fallback)
 * 2) Direct ru.wikipedia.org REST summary
 * 3) en.wikipedia.org langlinks -> ru.wikipedia.org summary (for Latin-only queries)
 * 4) ru.wikipedia.org list=search fallback (handles inflections/cases)
 */
class WikiLookupClient(
    private val cacheStore: WordLookupCacheStore? = null,
    private val ruBaseUrl: String = DEFAULT_RU_BASE_URL,
    private val enBaseUrl: String = DEFAULT_EN_BASE_URL,
    private val userAgent: String = DEFAULT_USER_AGENT,
    private val requestTimeoutMs: Long = DEFAULT_REQUEST_TIMEOUT_MS,
    private val totalTimeoutMs: Long = DEFAULT_TOTAL_TIMEOUT_MS,
    private val cacheTtlMs: Long = DEFAULT_CACHE_TTL_MS,
    private val nowProvider: () -> Instant = { Instant.now() },
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) {
    private val json = Json { ignoreUnknownKeys = true }

    suspend fun lookup(
        rawQuery: String,
        overrideCacheStore: WordLookupCacheStore? = cacheStore,
    ): WordLookupResult {
        val norm = normalizeQuery(rawQuery)
        val key = cacheKey(norm)
        val now = nowProvider()

        var stale: WordLookupResult? = null
        if (overrideCacheStore != null) {
            val cached = runCatching { overrideCacheStore.get(key) }.getOrNull()
            if (cached != null) {
                val cachedInstant = runCatching { Instant.parse(cached.cachedAt) }.getOrNull()
                if (cachedInstant != null && Duration.between(cachedInstant, now).toMillis() <= resolvedCacheTtlMs()) {
                    return cached.copy(query = norm, fromCache = true)
                }
                stale = cached
            }
        }

        var firstErr: Throwable? = null
        fun recordErr(t: Throwable) {
            if (firstErr == null) {
                firstErr = t
            }
        }

        var resolved: WordLookupResult? = null
        try {
            withContext(ioDispatcher) {
                withTimeout(resolvedTotalTimeoutMs()) {
                    // Attempt A: direct RU Wikipedia REST summary.
                    resolved = runStep(::recordErr) { fetchRuSummary(norm) }

                    // Attempt B: for Latin-only queries, resolve Russian article title via EN langlinks.
                    if (resolved == null && isLatinOnly(norm)) {
                        currentCoroutineContext().ensureActive()
                        val ruTitle = runStep(::recordErr) { fetchEnToRuLanglink(norm) }
                        if (!ruTitle.isNullOrBlank()) {
                            currentCoroutineContext().ensureActive()
                            resolved = runStep(::recordErr) { fetchRuSummary(ruTitle) }
                        }
                    }

                    // Attempt C: fallback to RU Wikipedia search (handles inflections/cases).
                    if (resolved == null) {
                        currentCoroutineContext().ensureActive()
                        val searchTitle = runStep(::recordErr) { fetchRuSearchTitle(norm) }
                        if (!searchTitle.isNullOrBlank()) {
                            currentCoroutineContext().ensureActive()
                            resolved = runStep(::recordErr) { fetchRuSummary(searchTitle) }
                        }
                    }
                }
            }
        } catch (timeout: TimeoutCancellationException) {
            recordErr(timeout)
        }

        val hit = resolved
        if (hit != null) {
            val finalResult = hit.copy(
                query = norm,
                source = SOURCE_RU_WIKIPEDIA,
                cachedAt = DateTimeFormatter.ISO_INSTANT.format(now.truncatedTo(ChronoUnit.SECONDS)),
                fromCache = false,
            )
            if (overrideCacheStore != null) {
                runCatching { overrideCacheStore.save(key, finalResult) }
            }
            return finalResult
        }

        val err = firstErr
        if (err != null) {
            if (stale != null) {
                return stale.copy(query = norm, fromCache = true)
            }
            throw WordLookupException.NetworkFailure(
                err.message ?: "Ошибка сети при обращении к Википедии",
                err,
            )
        }

        return WordLookupResult(
            query = norm,
            type = WordLookupType.NOT_FOUND,
            source = SOURCE_RU_WIKIPEDIA,
        )
    }

    private suspend inline fun <T> runStep(
        crossinline recordErr: (Throwable) -> Unit,
        crossinline block: suspend () -> T?,
    ): T? {
        return try {
            block()
        } catch (e: IOException) {
            recordErr(e)
            null
        } catch (e: Exception) {
            if (e is kotlinx.coroutines.CancellationException) throw e
            recordErr(e)
            null
        }
    }

    private suspend fun fetchRuSummary(title: String): WordLookupResult? {
        val ruBase = resolvedRuBaseUrl()
        val endpoint = "$ruBase/api/rest_v1/page/summary/${encodePathSegment(title)}?redirect=true"
        val (status, body) = doGet(endpoint)
        if (status == HttpURLConnection.HTTP_NOT_FOUND) {
            return null
        }
        if (status != HttpURLConnection.HTTP_OK) {
            throw IOException("ru wikipedia summary HTTP $status")
        }

        val parsed = try {
            json.decodeFromString<WikiSummaryResponse>(body.toString(StandardCharsets.UTF_8))
        } catch (e: Exception) {
            throw IOException("decode ru wikipedia summary: ${e.message}", e)
        }

        if (parsed.extract.isBlank() || parsed.type == "no-extract") {
            return null
        }

        val pageType = if (parsed.type == WordLookupType.DISAMBIGUATION) {
            WordLookupType.DISAMBIGUATION
        } else {
            WordLookupType.STANDARD
        }

        val pageTitle = parsed.title.trim().ifEmpty { title }
        val desktopPage = parsed.contentUrls?.desktop?.page?.trim().orEmpty()
        val pageUrl = desktopPage.ifEmpty {
            "$ruBase/wiki/${encodePathSegment(pageTitle.replace(' ', '_'))}"
        }

        return WordLookupResult(
            query = title,
            title = pageTitle,
            description = parsed.description.trim(),
            extract = parsed.extract.trim(),
            type = pageType,
            url = pageUrl,
        )
    }

    private suspend fun fetchEnToRuLanglink(term: String): String? {
        val enBase = resolvedEnBaseUrl()
        val endpoint =
            "$enBase/w/api.php?action=query&titles=${encodeQueryParam(term)}&prop=langlinks&lllang=ru&redirects=1&format=json"
        val (status, body) = doGet(endpoint)
        if (status != HttpURLConnection.HTTP_OK) {
            throw IOException("en wikipedia langlinks HTTP $status")
        }

        val parsed = try {
            json.decodeFromString<EnLanglinksResponse>(body.toString(StandardCharsets.UTF_8))
        } catch (e: Exception) {
            throw IOException("decode en wikipedia langlinks: ${e.message}", e)
        }

        val pages = parsed.query?.pages ?: return null
        for (page in pages.values) {
            for (ll in page.langlinks) {
                val title = ll.title.trim()
                if (title.isNotEmpty()) {
                    return title
                }
            }
        }
        return null
    }

    private suspend fun fetchRuSearchTitle(term: String): String? {
        val ruBase = resolvedRuBaseUrl()
        val endpoint =
            "$ruBase/w/api.php?action=query&list=search&srsearch=${encodeQueryParam(term)}&srlimit=1&format=json&utf8=1"
        val (status, body) = doGet(endpoint)
        if (status != HttpURLConnection.HTTP_OK) {
            throw IOException("ru wikipedia search HTTP $status")
        }

        val parsed = try {
            json.decodeFromString<RuSearchResponse>(body.toString(StandardCharsets.UTF_8))
        } catch (e: Exception) {
            throw IOException("decode ru wikipedia search: ${e.message}", e)
        }

        val first = parsed.query?.search?.firstOrNull()?.title?.trim().orEmpty()
        return first.ifEmpty { null }
    }

    private suspend fun doGet(rawUrl: String): Pair<Int, ByteArray> = withContext(ioDispatcher) {
        val timeoutMs = resolvedRequestTimeoutMs().toInt().coerceAtLeast(1)
        val conn = (URL(rawUrl).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = timeoutMs
            readTimeout = timeoutMs
            instanceFollowRedirects = true
            setRequestProperty("User-Agent", resolvedUserAgent())
            setRequestProperty("Accept", "application/json")
        }
        try {
            val status = conn.responseCode
            if (status != HttpURLConnection.HTTP_OK) {
                runCatching { conn.errorStream?.close() }
                return@withContext status to ByteArray(0)
            }
            val bytes = conn.inputStream.use { input ->
                val out = ByteArrayOutputStream()
                val buf = ByteArray(8192)
                var total = 0
                while (total < MAX_RESPONSE_BYTES) {
                    val toRead = minOf(buf.size, MAX_RESPONSE_BYTES - total)
                    val read = input.read(buf, 0, toRead)
                    if (read <= 0) break
                    out.write(buf, 0, read)
                    total += read
                }
                out.toByteArray()
            }
            status to bytes
        } finally {
            conn.disconnect()
        }
    }

    private fun resolvedRuBaseUrl(): String =
        ruBaseUrl.trim().trimEnd('/').ifEmpty { DEFAULT_RU_BASE_URL }

    private fun resolvedEnBaseUrl(): String =
        enBaseUrl.trim().trimEnd('/').ifEmpty { DEFAULT_EN_BASE_URL }

    private fun resolvedUserAgent(): String =
        userAgent.trim().ifEmpty { DEFAULT_USER_AGENT }

    private fun resolvedRequestTimeoutMs(): Long =
        if (requestTimeoutMs > 0L) requestTimeoutMs else DEFAULT_REQUEST_TIMEOUT_MS

    private fun resolvedTotalTimeoutMs(): Long =
        if (totalTimeoutMs > 0L) totalTimeoutMs else DEFAULT_TOTAL_TIMEOUT_MS

    private fun resolvedCacheTtlMs(): Long =
        if (cacheTtlMs > 0L) cacheTtlMs else DEFAULT_CACHE_TTL_MS

    @Serializable
    private data class WikiSummaryResponse(
        val type: String = "",
        val title: String = "",
        val description: String = "",
        val extract: String = "",
        @SerialName("content_urls")
        val contentUrls: ContentUrls? = null,
    ) {
        @Serializable
        data class ContentUrls(
            val desktop: DesktopUrls? = null,
        )

        @Serializable
        data class DesktopUrls(
            val page: String = "",
        )
    }

    @Serializable
    private data class EnLanglinksResponse(
        val query: QueryPayload? = null,
    ) {
        @Serializable
        data class QueryPayload(
            val pages: Map<String, PagePayload> = emptyMap(),
        )

        @Serializable
        data class PagePayload(
            val langlinks: List<LanglinkItem> = emptyList(),
        )

        @Serializable
        data class LanglinkItem(
            val lang: String = "",
            @SerialName("*")
            val title: String = "",
        )
    }

    @Serializable
    private data class RuSearchResponse(
        val query: QueryPayload? = null,
    ) {
        @Serializable
        data class QueryPayload(
            val search: List<SearchItem> = emptyList(),
        )

        @Serializable
        data class SearchItem(
            val title: String = "",
        )
    }

    companion object {
        const val DEFAULT_RU_BASE_URL = "https://ru.wikipedia.org"
        const val DEFAULT_EN_BASE_URL = "https://en.wikipedia.org"
        const val DEFAULT_USER_AGENT = "MyRreader/1.3 (https://github.com/local/myrreader)"
        const val DEFAULT_REQUEST_TIMEOUT_MS = 2_000L
        const val DEFAULT_TOTAL_TIMEOUT_MS = 4_500L
        const val DEFAULT_CACHE_TTL_MS = 30L * 24L * 60L * 60L * 1000L
        const val MAX_QUERY_CODEPOINTS = 120
        const val SOURCE_RU_WIKIPEDIA = "ru.wikipedia.org"
        private const val MAX_RESPONSE_BYTES = 1 shl 20 // 1 MiB

        private const val TRIM_CUTSET = " \t\r\n«»\"'„“”‚‘.,:;!?()[]{}—–-…"
        private val WHITESPACE_REGEX = Regex("\\s+")

        /**
         * Trims outer whitespace/punctuation, collapses internal whitespace,
         * and enforces the 120-code-point query limit.
         */
        fun normalizeQuery(raw: String): String {
            val trimmed = raw.trim { it in TRIM_CUTSET || it.isWhitespace() }
            if (trimmed.isEmpty()) {
                throw WordLookupException.EmptyQuery()
            }
            val parts = trimmed.split(WHITESPACE_REGEX).filter { it.isNotEmpty() }
            if (parts.isEmpty()) {
                throw WordLookupException.EmptyQuery()
            }
            val norm = parts.joinToString(" ")
            if (norm.codePointCount(0, norm.length) > MAX_QUERY_CODEPOINTS) {
                throw WordLookupException.QueryTooLong(MAX_QUERY_CODEPOINTS)
            }
            return norm
        }

        fun normalizeQueryOrNull(raw: String): String? =
            try {
                normalizeQuery(raw)
            } catch (_: WordLookupException.EmptyQuery) {
                null
            } catch (_: WordLookupException.QueryTooLong) {
                null
            }

        fun isEligible(raw: String): Boolean = normalizeQueryOrNull(raw) != null

        fun buildWikipediaSearchUrl(query: String): String {
            val clean = query.trim()
            if (clean.isEmpty()) return DEFAULT_RU_BASE_URL
            return "$DEFAULT_RU_BASE_URL/w/index.php?search=${encodeQueryParam(clean)}"
        }

        fun cacheKey(norm: String): String = norm.lowercase(Locale.ROOT)

        fun isLatinOnly(s: String): Boolean {
            var hasLatin = false
            var i = 0
            while (i < s.length) {
                val cp = s.codePointAt(i)
                i += Character.charCount(cp)
                val script = Character.UnicodeScript.of(cp)
                if (script == Character.UnicodeScript.CYRILLIC) {
                    return false
                }
                if (script == Character.UnicodeScript.LATIN) {
                    hasLatin = true
                }
            }
            return hasLatin
        }

        private fun encodePathSegment(value: String): String =
            URLEncoder.encode(value, StandardCharsets.UTF_8.name())
                .replace("+", "%20")
                .replace("%7E", "~")

        private fun encodeQueryParam(value: String): String =
            URLEncoder.encode(value, StandardCharsets.UTF_8.name())
    }
}
