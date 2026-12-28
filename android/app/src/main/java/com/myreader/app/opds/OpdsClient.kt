package com.myreader.app.opds

import android.util.Base64
import android.util.Xml
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import org.xmlpull.v1.XmlPullParser
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.net.URLEncoder
import java.nio.charset.Charset
import java.nio.charset.StandardCharsets
import java.util.zip.ZipInputStream

class OpdsClient(
    private val repository: LibraryRepository,
    private val storage: AppStorage,
    private val bookImporter: BookImporter,
) {
    private val json = LibraryRepository.defaultJson

    suspend fun getCatalogs(): List<OpdsCatalogConfig> = withContext(Dispatchers.IO) {
        val raw = repository.getSettingValue(KEY_OPDS_CATALOGS)
        if (raw.isNullOrBlank()) {
            return@withContext DefaultOpdsCatalogs.presets
        }
        runCatching {
            val list = json.decodeFromString<List<OpdsCatalogConfig>>(raw)
            val resolved = list.ifEmpty { DefaultOpdsCatalogs.presets }
            var migrated = false
            val updated = resolved.map { cfg ->
                if (cfg.id == "librusec" && cfg.url.equals("https://lib.rus.ec/opds", ignoreCase = true)) {
                    migrated = true
                    cfg.copy(url = "http://lib.rus.ec/opds")
                } else {
                    cfg
                }
            }
            if (migrated) {
                saveCatalogs(updated)
            }
            updated
        }.getOrElse { DefaultOpdsCatalogs.presets }
    }

    suspend fun saveCatalogs(catalogs: List<OpdsCatalogConfig>) = withContext(Dispatchers.IO) {
        repository.saveSettingValue(KEY_OPDS_CATALOGS, json.encodeToString(catalogs))
    }

    suspend fun addCatalog(name: String, url: String, username: String = "", password: String = ""): List<OpdsCatalogConfig> {
        val cleanName = name.trim().ifEmpty { "OPDS-каталог" }
        val trimmedUrl = url.trim()
        val withScheme = if (trimmedUrl.contains("://")) {
            trimmedUrl
        } else {
            val lower = trimmedUrl.lowercase()
            if (lower.startsWith("localhost") || lower.startsWith("127.0.0.1") || lower.startsWith("[::1]")) {
                "http://$trimmedUrl"
            } else {
                "https://$trimmedUrl"
            }
        }
        val cleanUrl = validateHttpUrl(withScheme)
        val current = getCatalogs().toMutableList()
        current.add(
            OpdsCatalogConfig(
                id = "custom_${System.currentTimeMillis()}",
                name = cleanName,
                url = cleanUrl,
                username = username.trim(),
                password = password,
            )
        )
        saveCatalogs(current)
        return current
    }

    suspend fun fetchFeed(url: String, catalog: OpdsCatalogConfig): OpdsFeed = withContext(Dispatchers.IO) {
        val (bytes, contentType) = httpGetBytesWithRetry(url, catalog, MAX_FEED_BYTES)
        val charset = detectCharset(bytes, contentType)
        parseAtomFeed(bytes, url, charset)
    }

    suspend fun searchFeed(
        searchTemplateOrUrl: String,
        query: String,
        catalog: OpdsCatalogConfig,
    ): OpdsFeed = withContext(Dispatchers.IO) {
        val targetUrl = buildSearchUrl(searchTemplateOrUrl, query)
        fetchFeed(targetUrl, catalog)
    }

    suspend fun downloadBook(
        url: String,
        preferredName: String,
        mime: String,
        catalog: OpdsCatalogConfig,
    ): Long = withContext(Dispatchers.IO) {
        val tmpFile = File(storage.mediaCacheDir, "opds_${System.currentTimeMillis()}.tmp")
        try {
            val respContentType = httpDownloadToFileWithRetry(url, catalog, tmpFile, MAX_BOOK_BYTES)
            val fileSize = tmpFile.length()
            if (fileSize <= 0L) error("Сервер вернул пустой файл")
            val head = ByteArray(minOf(4096L, fileSize).toInt())
            tmpFile.inputStream().use { inp ->
                var off = 0
                while (off < head.size) {
                    val read = inp.read(head, off, head.size - off)
                    if (read <= 0) break
                    off += read
                }
            }
            if (looksLikeHtml(head, respContentType)) {
                error("Каталог вернул веб-страницу вместо файла книги (возможно, требуется вход в браузере)")
            }
            val ext = detectExtensionFromFile(preferredName, url, mime, respContentType, head, tmpFile)
            val safeBase = preferredName.trim()
                .replace(Regex("[\\\\/:*?\"<>|]"), "_")
                .ifEmpty { "opds_book_${System.currentTimeMillis()}" }
            val lowBase = safeBase.lowercase()
            val finalName = if (
                lowBase.endsWith(".fb2") ||
                lowBase.endsWith(".fb2.zip") ||
                lowBase.endsWith(".epub")
            ) {
                safeBase
            } else {
                "$safeBase$ext"
            }
            bookImporter.importDownloadedBook(tmpFile, finalName)
        } finally {
            tmpFile.delete()
        }
    }

    internal fun detectExtension(
        preferredName: String,
        url: String,
        mime: String,
        respContentType: String,
        bytes: ByteArray,
    ): String {
        return detectExtensionInternal(
            preferredName = preferredName,
            url = url,
            mime = mime,
            respContentType = respContentType,
            head = bytes,
            zipStreamProvider = { ByteArrayInputStream(bytes) },
        )
    }

    private fun detectExtensionFromFile(
        preferredName: String,
        url: String,
        mime: String,
        respContentType: String,
        head: ByteArray,
        file: File,
    ): String {
        return detectExtensionInternal(
            preferredName = preferredName,
            url = url,
            mime = mime,
            respContentType = respContentType,
            head = head,
            zipStreamProvider = { file.inputStream() },
        )
    }

    private fun detectExtensionInternal(
        preferredName: String,
        url: String,
        mime: String,
        respContentType: String,
        head: ByteArray,
        zipStreamProvider: () -> InputStream,
    ): String {
        val lowName = preferredName.lowercase()
        val lowUrl = url.lowercase()
        val lowMime = "$mime $respContentType".lowercase()
        val isZipHeader = head.size >= 4 &&
            head[0] == 0x50.toByte() &&
            head[1] == 0x4B.toByte() &&
            (head[2] == 0x03.toByte() || head[2] == 0x05.toByte() || head[2] == 0x07.toByte())

        if (isZipHeader) {
            var hasEpubMarker = false
            var hasFb2Entry = false
            val zipOk = runCatching {
                ZipInputStream(zipStreamProvider()).use { zis ->
                    while (true) {
                        val entry = zis.nextEntry ?: break
                        val name = entry.name.lowercase()
                        if (name == "meta-inf/container.xml" || name == "mimetype") {
                            hasEpubMarker = true
                            break
                        }
                        if (name.endsWith(".fb2")) {
                            hasFb2Entry = true
                        }
                    }
                }
            }.isSuccess
            if (!zipOk) error("Скачанный архив повреждён")
            if (hasEpubMarker) return ".epub"
            if (hasFb2Entry) return ".fb2.zip"
            if (lowMime.contains("fb2") || lowName.endsWith(".fb2.zip") || lowUrl.contains("fb2.zip")) return ".fb2.zip"
            if (lowMime.contains("epub") || lowName.endsWith(".epub") || lowUrl.endsWith(".epub")) return ".epub"
            error("Архив не содержит поддерживаемых книг (.fb2 или .epub)")
        }

        val headStr = String(head, 0, minOf(head.size, 4096), StandardCharsets.ISO_8859_1).lowercase()
        if (headStr.contains("<fictionbook")) return ".fb2"
        if (lowMime.contains("fb2") && headStr.contains("<?xml")) return ".fb2"
        return when {
            lowName.endsWith(".epub") || lowMime.contains("epub") || lowUrl.endsWith(".epub") || lowUrl.contains("/epub") -> ".epub"
            lowName.endsWith(".fb2.zip") || lowUrl.contains("fb2.zip") || lowMime.contains("fb2+zip") -> ".fb2.zip"
            lowName.endsWith(".fb2") || lowMime.contains("fictionbook") || lowUrl.endsWith(".fb2") || lowUrl.contains("/fb2") -> ".fb2"
            else -> error("Формат скачанного файла не поддерживается (.fb2.zip, .fb2, .epub)")
        }
    }

    private fun httpGetBytesWithRetry(urlStr: String, catalog: OpdsCatalogConfig, maxBytes: Long): Pair<ByteArray, String> {
        return withHttpRetry {
            executeGet(urlStr, catalog, maxRedirects = 5) { inp, ct ->
                readBytesLimited(inp, maxBytes) to ct
            }
        }
    }

    private fun httpDownloadToFileWithRetry(urlStr: String, catalog: OpdsCatalogConfig, destFile: File, maxBytes: Long): String {
        return withHttpRetry {
            executeGet(urlStr, catalog, maxRedirects = 5) { inp, ct ->
                copyStreamLimited(inp, destFile, maxBytes)
                ct
            }
        }
    }

    private fun <T> withHttpRetry(block: () -> T): T {
        val retryDelays = longArrayOf(0L, 600L, 1200L)
        var lastErr: Throwable? = null
        for ((attempt, delayMs) in retryDelays.withIndex()) {
            if (delayMs > 0L) {
                Thread.sleep(delayMs)
            }
            try {
                return block()
            } catch (t: Throwable) {
                lastErr = t
                val msg = t.message.orEmpty().lowercase()
                val retryable = t is java.io.EOFException ||
                    t is java.net.SocketException ||
                    msg.contains("http 429") ||
                    msg.contains("http 502") ||
                    msg.contains("http 503") ||
                    msg.contains("http 504") ||
                    msg.contains("timed out") ||
                    msg.contains("unexpected end of stream") ||
                    msg.contains("empty reply")
                if (!retryable || attempt == retryDelays.lastIndex) throw t
            }
        }
        throw lastErr ?: IllegalStateException("Ошибка сети OPDS")
    }

    private fun <T> executeGet(
        urlStr: String,
        catalog: OpdsCatalogConfig,
        maxRedirects: Int,
        reader: (InputStream, String) -> T,
    ): T {
        var currentUrl = validateHttpUrl(urlStr)
        repeat(maxRedirects + 1) {
            val conn = (URL(currentUrl).openConnection() as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = 15_000
                readTimeout = 30_000
                requestMethod = "GET"
                setRequestProperty("User-Agent", "MyReader-Android/1.0 (OPDS)")
                setRequestProperty("Accept", "application/atom+xml, application/xml, text/xml, */*")
                if (catalog.username.isNotBlank() && credentialsAllowedFor(catalog.url, currentUrl)) {
                    val creds = "${catalog.username}:${catalog.password}"
                    val b64 = Base64.encodeToString(creds.toByteArray(StandardCharsets.UTF_8), Base64.NO_WRAP)
                    setRequestProperty("Authorization", "Basic $b64")
                }
            }
            try {
                val code = conn.responseCode
                if (code in 300..399) {
                    val loc = conn.getHeaderField("Location")
                        ?: error("Редирект без Location ($code)")
                    currentUrl = validateHttpUrl(resolveUrl(currentUrl, loc))
                } else if (code in 200..299) {
                    val ct = conn.contentType.orEmpty()
                    return conn.inputStream.use { inp -> reader(inp, ct) }
                } else {
                    error(translateHttpError(code))
                }
            } finally {
                conn.disconnect()
            }
        }
        error("Слишком много редиректов OPDS")
    }

    private fun translateHttpError(code: Int): String = when (code) {
        401 -> "Каталог требует вход (HTTP 401): проверьте логин и пароль"
        403 -> "Доступ запрещён сервером каталога (HTTP 403)"
        404 -> "Раздел или книга не найдены (HTTP 404)"
        429 -> "Слишком много запросов к каталогу (HTTP 429), попробуйте позже"
        in 500..599 -> "Сервер каталога временно недоступен (HTTP $code)"
        else -> "Ошибка HTTP $code при обращении к каталогу"
    }

    private fun detectCharset(bytes: ByteArray, contentType: String): Charset {
        val lowCt = contentType.lowercase()
        if (lowCt.contains("windows-1251") || lowCt.contains("cp1251")) {
            return Charset.forName("windows-1251")
        }
        val head = String(bytes, 0, minOf(bytes.size, 512), StandardCharsets.ISO_8859_1).lowercase()
        if (head.contains("windows-1251") || head.contains("cp1251")) {
            return Charset.forName("windows-1251")
        }
        return StandardCharsets.UTF_8
    }

    companion object {
        const val KEY_OPDS_CATALOGS = "opds_catalogs"
        internal const val MAX_FEED_BYTES = 16L * 1024L * 1024L
        internal const val MAX_BOOK_BYTES = 150L * 1024L * 1024L

        internal fun validateHttpUrl(raw: String): String {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) error("Пустой URL каталога")
            val uri = runCatching { URI(trimmed) }.getOrElse { error("Некорректный URL каталога") }
            val scheme = uri.scheme?.lowercase().orEmpty()
            if (scheme != "http" && scheme != "https") {
                error("Поддерживаются только протоколы http:// и https://")
            }
            if (uri.host.isNullOrBlank()) {
                error("В URL отсутствует адрес сервера")
            }
            return trimmed
        }

        internal fun looksLikeHtml(head: ByteArray, contentType: String): Boolean {
            val ct = contentType.lowercase()
            val trimmed = String(head, 0, minOf(head.size, 2048), StandardCharsets.ISO_8859_1)
                .trim()
                .lowercase()
            if (trimmed.startsWith("<!doctype html") || trimmed.startsWith("<html")) return true
            if (ct.contains("text/html") && !trimmed.contains("<fictionbook") && !trimmed.startsWith("pk")) return true
            return false
        }

        internal fun readBytesLimited(inp: InputStream, maxBytes: Long): ByteArray {
            val out = ByteArrayOutputStream()
            val buf = ByteArray(16 * 1024)
            var total = 0L
            while (true) {
                val n = inp.read(buf)
                if (n <= 0) break
                total += n
                if (total > maxBytes) {
                    error("Ответ каталога превышает допустимый размер (${maxBytes / (1024 * 1024)} МБ)")
                }
                out.write(buf, 0, n)
            }
            return out.toByteArray()
        }

        private fun copyStreamLimited(inp: InputStream, destFile: File, maxBytes: Long) {
            FileOutputStream(destFile).use { out ->
                val buf = ByteArray(32 * 1024)
                var total = 0L
                while (true) {
                    val n = inp.read(buf)
                    if (n <= 0) break
                    total += n
                    if (total > maxBytes) {
                        error("Размер файла книги превышает лимит (${maxBytes / (1024 * 1024)} МБ)")
                    }
                    out.write(buf, 0, n)
                }
            }
        }

        private fun stripUtf8Bom(bytes: ByteArray): ByteArray {
            return if (bytes.size >= 3 &&
                bytes[0] == 0xEF.toByte() &&
                bytes[1] == 0xBB.toByte() &&
                bytes[2] == 0xBF.toByte()
            ) {
                bytes.copyOfRange(3, bytes.size)
            } else {
                bytes
            }
        }

        fun parseAtomFeed(bytes: ByteArray, baseUrl: String, charset: Charset = StandardCharsets.UTF_8): OpdsFeed {
            val cleanBytes = stripUtf8Bom(bytes)
            val parser = Xml.newPullParser()
            parser.setFeature(XmlPullParser.FEATURE_PROCESS_NAMESPACES, false)
            parser.setInput(ByteArrayInputStream(cleanBytes).reader(charset))

            var feedTitle = ""
            var searchHref: String? = null
            var nextHref: String? = null
            val entries = mutableListOf<OpdsEntry>()

            var inEntry = false
            var inAuthor = false
            var summaryDepth = 0
            var curId = ""
            var curTitle = ""
            var curAuthor = ""
            var curSummary = ""
            val curLinks = mutableListOf<OpdsLink>()
            var currentTag = ""

            var eventType = parser.eventType
            while (eventType != XmlPullParser.END_DOCUMENT) {
                when (eventType) {
                    XmlPullParser.START_TAG -> {
                        val name = parser.name.substringAfter(':').lowercase()
                        if (inEntry && summaryDepth > 0) {
                            summaryDepth++
                            if (name == "br" || name == "p" || name == "div") {
                                curSummary += " "
                            }
                        } else {
                            currentTag = name
                            when (name) {
                                "entry" -> {
                                    inEntry = true
                                    inAuthor = false
                                    summaryDepth = 0
                                    curId = ""
                                    curTitle = ""
                                    curAuthor = ""
                                    curSummary = ""
                                    curLinks.clear()
                                }
                                "author" -> if (inEntry) inAuthor = true
                                "summary", "content" -> if (inEntry) summaryDepth = 1
                                "link" -> {
                                    val href = parser.getAttributeValue(null, "href").orEmpty().trim()
                                    val rel = parser.getAttributeValue(null, "rel").orEmpty().lowercase()
                                    val type = parser.getAttributeValue(null, "type").orEmpty().lowercase()
                                    val title = parser.getAttributeValue(null, "title").orEmpty()
                                    if (href.isNotEmpty()) {
                                        val resolved = resolveUrl(baseUrl, href)
                                        val relTokens = rel.split(Regex("\\s+")).filter { it.isNotEmpty() }
                                        if (!inEntry) {
                                            if ("search" in relTokens) {
                                                // Accept direct templates containing {searchTerms} even if server declares opensearchdescription+xml (e.g. Librusec).
                                                if (resolved.contains("{searchTerms")) {
                                                    if (searchHref == null || !searchHref.contains("{searchTerms")) {
                                                        searchHref = resolved
                                                    }
                                                } else if (searchHref == null && (type.contains("atom+xml") || type.contains("opds"))) {
                                                    searchHref = resolved
                                                }
                                            } else if ("next" in relTokens) {
                                                nextHref = resolved
                                            }
                                        } else {
                                            curLinks.add(OpdsLink(resolved, rel, type, title))
                                        }
                                    }
                                }
                            }
                        }
                    }
                    XmlPullParser.TEXT -> {
                        val txt = parser.text.orEmpty()
                        if (txt.isNotBlank()) {
                            if (!inEntry) {
                                if (currentTag == "title" && feedTitle.isEmpty()) {
                                    feedTitle = txt.trim()
                                }
                            } else if (summaryDepth > 0) {
                                curSummary += txt
                            } else {
                                when (currentTag) {
                                    "id" -> if (curId.isEmpty()) curId = txt.trim()
                                    "title" -> curTitle += txt
                                    "name" -> if (inAuthor) {
                                        val cleanAuthor = txt.trim()
                                        curAuthor = if (curAuthor.isEmpty()) cleanAuthor else "$curAuthor, $cleanAuthor"
                                    }
                                }
                            }
                        }
                    }
                    XmlPullParser.END_TAG -> {
                        val name = parser.name.substringAfter(':').lowercase()
                        if (inEntry && summaryDepth > 0) {
                            summaryDepth--
                            if (summaryDepth == 0) {
                                currentTag = ""
                            } else if (name == "p" || name == "div" || name == "br") {
                                curSummary += " "
                            }
                        } else {
                            if (name == "author") inAuthor = false
                            if (name == "entry" && inEntry) {
                                inEntry = false
                                inAuthor = false
                                summaryDepth = 0
                                val acqLink = pickBestAcquisitionLink(curLinks)
                                val navLink = curLinks.firstOrNull {
                                    (it.type.contains("atom+xml") || it.rel == "subsection" || it.rel == "alternate") &&
                                        !it.rel.contains("acquisition")
                                }
                                val coverLink = curLinks.firstOrNull {
                                    it.rel.contains("image") || it.rel.contains("thumbnail")
                                }
                                entries.add(
                                    OpdsEntry(
                                        id = curId.ifEmpty { "${entries.size}_$curTitle" },
                                        title = cleanHtml(curTitle).ifEmpty { "Без названия" },
                                        author = cleanHtml(curAuthor),
                                        summary = cleanHtml(curSummary).take(220),
                                        navigationHref = navLink?.href,
                                        acquisitionHref = acqLink?.href,
                                        acquisitionMime = acqLink?.type.orEmpty(),
                                        coverHref = coverLink?.href,
                                    )
                                )
                            }
                            currentTag = ""
                        }
                    }
                }
                eventType = parser.next()
            }

            return OpdsFeed(
                title = cleanHtml(feedTitle).ifEmpty { "OPDS-каталог" },
                searchHref = searchHref,
                nextHref = nextHref,
                entries = entries,
            )
        }

        private fun pickBestAcquisitionLink(links: List<OpdsLink>): OpdsLink? {
            val acq = links.filter {
                val relTokens = it.rel.split(Regex("\\s+")).filter { r -> r.isNotEmpty() }
                if ("http://opds-spec.org/acquisition/buy" in relTokens) return@filter false
                val lowHref = it.href.lowercase()
                relTokens.any { r -> r.startsWith("http://opds-spec.org/acquisition") } ||
                    it.rel.contains("acquisition") ||
                    it.type.contains("fictionbook") ||
                    it.type.contains("fb2") ||
                    it.type.contains("epub") ||
                    lowHref.contains("/fb2") ||
                    lowHref.endsWith(".epub") ||
                    lowHref.contains("/epub")
            }
            if (acq.isEmpty()) return null
            return acq.firstOrNull {
                val lowHref = it.href.lowercase()
                it.type.contains("fb2+zip") || lowHref.endsWith(".fb2.zip") || lowHref.endsWith("/fb2")
            }
                ?: acq.firstOrNull { it.type.contains("fictionbook") || it.type.contains("fb2") }
                ?: acq.firstOrNull {
                    val lowHref = it.href.lowercase()
                    it.type.contains("epub") || lowHref.endsWith(".epub") || lowHref.contains("/epub")
                }
                ?: acq.firstOrNull()
        }

        private fun cleanHtml(raw: String): String {
            return raw.replace(Regex("<[^>]+>"), " ")
                .replace("&quot;", "\"")
                .replace("&amp;", "&")
                .replace("&lt;", "<")
                .replace("&gt;", ">")
                .replace("&nbsp;", " ")
                .replace(Regex("\\s+"), " ")
                .trim()
        }

        internal fun buildSearchUrl(searchTemplateOrUrl: String, query: String): String {
            val tmpl = searchTemplateOrUrl.trim()
            val q = query.trim()
            val qMark = tmpl.indexOf('?')
            val placeholderIdx = tmpl.indexOf("{searchTerms")
            val encoded = URLEncoder.encode(q, "UTF-8")
            if (placeholderIdx < 0) {
                return if (qMark >= 0) {
                    "$tmpl&searchTerm=$encoded"
                } else {
                    "$tmpl?searchTerm=$encoded"
                }
            }
            val encodedForPos = if (qMark < 0 || placeholderIdx < qMark) {
                encoded.replace("+", "%20")
            } else {
                encoded
            }
            var result = tmpl
                .replace("{searchTerms}", encodedForPos)
                .replace("{searchTerms?}", encodedForPos)
            result = Regex("\\{[^}]+\\}").replace(result) { match ->
                val inner = match.value.removePrefix("{").removeSuffix("}")
                when {
                    inner.endsWith("?") -> ""
                    inner.equals("startpage", ignoreCase = true) || inner.equals("startindex", ignoreCase = true) -> "1"
                    inner.equals("count", ignoreCase = true) -> "20"
                    inner.equals("inputencoding", ignoreCase = true) || inner.equals("outputencoding", ignoreCase = true) -> "utf-8"
                    else -> ""
                }
            }
            val qIdx = result.indexOf('?')
            if (qIdx >= 0) {
                val base = result.substring(0, qIdx)
                val kept = result.substring(qIdx + 1)
                    .split('&')
                    .filter { part -> part.isNotEmpty() && !part.endsWith('=') }
                result = if (kept.isEmpty()) base else "$base?${kept.joinToString("&")}"
            }
            return result
        }

        fun resolveUrl(base: String, href: String): String {
            val resolved = runCatching {
                URI(base).resolve(href).toString()
            }.getOrElse {
                runCatching { URL(URL(base), href).toString() }.getOrElse { href }
            }
            return upgradeSameHostHttpToHttps(base, resolved)
        }

        private fun normalizeHost(host: String?): String {
            return host.orEmpty().trim().lowercase().removePrefix("www.")
        }

        /**
         * Basic Auth креды каталога отправляются только на хост каталога (или его поддомен)
         * и никогда при понижении https → http. Проверяется на каждом шаге редиректа, чтобы
         * враждебный фид не мог собрать логин/пароль через чужие URL обложек и скачиваний.
         * Зеркало Go `credentialsAllowedFor` (internal/opds/client.go).
         */
        internal fun credentialsAllowedFor(catalogUrl: String, targetUrl: String): Boolean {
            return runCatching {
                val baseUri = URI(catalogUrl.trim())
                val targetUri = URI(targetUrl.trim())
                val baseHost = normalizeHost(baseUri.host).removeSuffix(".")
                val targetHost = normalizeHost(targetUri.host).removeSuffix(".")
                if (baseHost.isEmpty() || targetHost.isEmpty()) return@runCatching false
                if (baseUri.scheme.equals("https", ignoreCase = true) &&
                    !targetUri.scheme.equals("https", ignoreCase = true)
                ) return@runCatching false
                targetHost == baseHost || targetHost.endsWith(".$baseHost")
            }.getOrDefault(false)
        }

        internal fun upgradeSameHostHttpToHttps(baseUrl: String, resolvedUrl: String): String {
            return runCatching {
                val baseUri = URI(baseUrl)
                val targetUri = URI(resolvedUrl)
                if (
                    baseUri.scheme.equals("https", ignoreCase = true) &&
                    targetUri.scheme.equals("http", ignoreCase = true)
                ) {
                    val baseHost = normalizeHost(baseUri.host)
                    val targetHost = normalizeHost(targetUri.host)
                    if (baseHost.isNotEmpty() && baseHost == targetHost) {
                        return@runCatching "https://" + resolvedUrl.substring("http://".length)
                    }
                }
                resolvedUrl
            }.getOrElse { resolvedUrl }
        }
    }
}
