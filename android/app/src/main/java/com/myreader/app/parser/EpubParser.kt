package com.myreader.app.parser

import com.myreader.app.parser.hyphen.RussianHyphenator
import org.xmlpull.v1.XmlPullParser
import org.xmlpull.v1.XmlPullParserFactory
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.StringReader
import java.nio.charset.StandardCharsets
import java.util.Locale
import java.util.zip.ZipEntry
import java.util.zip.ZipFile

/**
 * Native Kotlin EPUB 2 / EPUB 3 parser with parity to desktop `internal/parser/epub.go`:
 * - `META-INF/container.xml` -> OPF metadata (`dc:title`, `dc:creator`, `dc:subject`, `dc:language`, `dc:description`, Calibre/FB2/EPUB3 series, cover)
 * - OPF manifest + spine chapter traversal, splitting oversized XHTML sections (>150 KB)
 * - EPUB2 NCX (`toc.ncx`) and EPUB3 NAV (`properties="nav"`) table of contents with chapter fallback
 * - HTML sanitization (`<script>`/`<style>`/`on*`/`javascript:` removal), `<img src>` and `<svg><image xlink:href>` extraction to [mediaOutputDir]
 * - Russian Knuth-Liang soft hyphenation (`&shy;`) in HTML while keeping `plainText` clean
 */
object EpubParser {

    const val MAX_CHAPTER_HTML_BYTES = Fb2Parser.MAX_CHAPTER_HTML_BYTES

    private data class OpfItem(
        val id: String,
        val href: String,
        val mediaType: String,
        val properties: String,
    )

    private data class OpfData(
        val title: String,
        val author: String,
        val series: String,
        val seriesIndex: Int,
        val lang: String,
        val genres: List<String>,
        val annotation: String,
        val coverId: String,
        val manifestById: Map<String, OpfItem>,
        val navItem: OpfItem?,
        val ncxItem: OpfItem?,
        val coverItem: OpfItem?,
        val spineIdRefs: List<String>,
    )

    private class ZipArchiveIndex(private val zip: ZipFile) {
        private val exact = LinkedHashMap<String, ZipEntry>()
        private val lower = LinkedHashMap<String, ZipEntry>()

        init {
            val entries = zip.entries()
            while (entries.hasMoreElements()) {
                val entry = entries.nextElement()
                if (entry.isDirectory) continue
                val norm = normalizeZipPath(entry.name)
                if (norm.isNotEmpty()) {
                    exact[norm] = entry
                    lower.putIfAbsent(norm.lowercase(Locale.ROOT), entry)
                }
            }
        }

        fun readEntry(rawPath: String): ByteArray? {
            val cleaned = normalizeZipPath(rawPath)
            if (cleaned.isEmpty()) return null
            val direct = exact[cleaned] ?: lower[cleaned.lowercase(Locale.ROOT)]
            if (direct != null) {
                return zip.getInputStream(direct).use { it.readBytes() }
            }
            val unescaped = unescapePath(cleaned)
            if (unescaped != cleaned) {
                val decoded = exact[unescaped] ?: lower[unescaped.lowercase(Locale.ROOT)]
                if (decoded != null) {
                    return zip.getInputStream(decoded).use { it.readBytes() }
                }
            }
            return null
        }
    }

    private class EpubAssetRegistry(
        private val bookId: Long,
        private val archive: ZipArchiveIndex,
        private val mediaOutputDir: File?,
    ) {
        val assets = LinkedHashMap<String, AssetInfo>()
        private val pathToId = HashMap<String, String>()
        private val idToDimensions = HashMap<String, Pair<Int, Int>>()
        private var seq = 0

        fun register(zipPath: String): Triple<String, Pair<Int, Int>, String>? {
            val cleanKey = normalizeZipPath(zipPath)
            if (cleanKey.isEmpty()) return null
            pathToId[cleanKey]?.let { existingId ->
                val dims = idToDimensions[existingId] ?: (0 to 0)
                return Triple(existingId, dims, assetUrl(bookId, existingId))
            }

            val data = archive.readEntry(cleanKey)
            if (data == null || data.isEmpty()) return null

            val unescaped = unescapePath(cleanKey)
            pathToId[unescaped]?.let { existingId ->
                pathToId[cleanKey] = existingId
                val dims = idToDimensions[existingId] ?: (0 to 0)
                return Triple(existingId, dims, assetUrl(bookId, existingId))
            }

            seq++
            val mime = guessImageMime(cleanKey)
            val ext = extFromContentType(mime, cleanKey)
            val assetId = "asset_${seq.toString().padStart(4, '0')}.$ext"
            val dims = Fb2Parser.extractImageDimensions(data)
            val outFile = if (mediaOutputDir != null) {
                if (!mediaOutputDir.exists()) mediaOutputDir.mkdirs()
                File(mediaOutputDir, assetId).also { it.writeBytes(data) }
            } else {
                null
            }

            pathToId[cleanKey] = assetId
            pathToId[unescaped] = assetId
            idToDimensions[assetId] = dims
            assets[assetId] = AssetInfo(
                id = assetId,
                contentType = mime,
                file = outFile,
                width = dims.first,
                height = dims.second,
                bytes = if (outFile == null) data else null,
            )
            return Triple(assetId, dims, assetUrl(bookId, assetId))
        }
    }

    fun parseFile(
        file: File,
        bookId: Long = 0L,
        mediaOutputDir: File? = null,
    ): ParsedBook {
        if (mediaOutputDir != null && !mediaOutputDir.exists()) {
            mediaOutputDir.mkdirs()
        }

        ZipFile(file).use { zip ->
            val archive = ZipArchiveIndex(zip)
            val containerBytes = archive.readEntry("META-INF/container.xml")
                ?: throw IllegalArgumentException("META-INF/container.xml not found in ${file.name}")

            val rootFilePath = parseContainerOpfPath(containerBytes)
                ?: throw IllegalArgumentException("No rootfile in META-INF/container.xml")

            val opfPath = normalizeZipPath(rootFilePath)
            val opfDir = parentDir(opfPath)
            val opfBytes = archive.readEntry(opfPath)
                ?: throw IllegalArgumentException("OPF file not found: $opfPath")

            val opf = parseOpf(opfBytes, fallbackTitle = file.nameWithoutExtension)

            val coverAsset = extractCoverAsset(opf, opfDir, archive, mediaOutputDir)
            val registry = EpubAssetRegistry(bookId = bookId, archive = archive, mediaOutputDir = mediaOutputDir)

            val chapters = ArrayList<ParsedChapter>()
            val spinePathToIdx = LinkedHashMap<String, Int>()

            for (idRef in opf.spineIdRefs) {
                val item = opf.manifestById[idRef] ?: continue
                val itemZipPath = resolveZipPath(opfDir, item.href)
                val rawXhtml = archive.readEntry(itemZipPath) ?: continue

                val firstChIdx = chapters.size
                spinePathToIdx[itemZipPath] = firstChIdx
                spinePathToIdx[itemZipPath.lowercase(Locale.ROOT)] = firstChIdx
                val unescaped = unescapePath(itemZipPath)
                if (unescaped != itemZipPath) {
                    spinePathToIdx[unescaped] = firstChIdx
                    spinePathToIdx[unescaped.lowercase(Locale.ROOT)] = firstChIdx
                }

                val splitChapters = extractEpubChapters(
                    raw = rawXhtml,
                    chapterDir = parentDir(itemZipPath),
                    registry = registry,
                    startIdx = firstChIdx,
                )
                chapters.addAll(splitChapters)
            }

            // Parse TOC: EPUB2 NCX first, then EPUB3 NAV, then chapter fallback
            var toc = emptyList<TocItem>()
            if (opf.ncxItem != null) {
                val ncxPath = resolveZipPath(opfDir, opf.ncxItem.href)
                val ncxBytes = archive.readEntry(ncxPath)
                if (ncxBytes != null) {
                    toc = runCatching {
                        parseNcxToc(ncxBytes, parentDir(ncxPath), spinePathToIdx)
                    }.getOrDefault(emptyList())
                }
            }
            if (toc.isEmpty() && opf.navItem != null) {
                val navPath = resolveZipPath(opfDir, opf.navItem.href)
                val navBytes = archive.readEntry(navPath)
                if (navBytes != null) {
                    toc = runCatching {
                        parseEpub3Nav(navBytes, parentDir(navPath), spinePathToIdx)
                    }.getOrDefault(emptyList())
                }
            }
            if (toc.isEmpty()) {
                toc = chapters.mapIndexed { idx, ch ->
                    TocItem(
                        id = "ch-$idx",
                        title = ch.title.ifEmpty { "Глава ${idx + 1}" },
                        level = 0,
                        chapterIdx = idx,
                    )
                }
            }

            val tocTitleByChapter = HashMap<Int, String>(toc.size)
            for (item in toc) {
                if (!tocTitleByChapter.containsKey(item.chapterIdx) && item.title.isNotEmpty()) {
                    tocTitleByChapter[item.chapterIdx] = item.title
                }
            }

            var runningChars = 0
            val chaptersWithOffsets = chapters.mapIndexed { idx, ch ->
                val resolvedTitle = tocTitleByChapter[idx]?.takeIf { it.isNotEmpty() }
                    ?: ch.title.ifEmpty { "Глава ${idx + 1}" }
                val len = ch.plainText.codePointCount(0, ch.plainText.length)
                val start = runningChars
                runningChars += len
                ch.copy(title = resolvedTitle, charLength = len, startChar = start)
            }

            val totalChars = runningChars
            val finalChapters = chaptersWithOffsets.map { ch ->
                val startPct = if (totalChars > 0) ch.startChar.toDouble() * 100.0 / totalChars else 0.0
                val endPct = if (totalChars > 0) (ch.startChar + ch.charLength).toDouble() * 100.0 / totalChars else 100.0
                ch.copy(startPct = startPct, endPct = endPct)
            }

            val excerpt = buildExcerpt(finalChapters, maxChars = 800)

            return ParsedBook(
                title = opf.title,
                author = opf.author,
                series = opf.series,
                seriesIndex = opf.seriesIndex,
                lang = opf.lang,
                genres = opf.genres,
                annotation = opf.annotation,
                excerpt = excerpt,
                format = "epub",
                coverAsset = coverAsset,
                chapters = finalChapters,
                toc = toc,
                notes = emptyMap(),
                assets = registry.assets,
                totalChars = totalChars,
            )
        }
    }

    private fun parseContainerOpfPath(containerBytes: ByteArray): String? {
        val parser = newXmlPullParser(EpubHtml.decodeBytes(containerBytes))
        var fallback: String? = null
        var event = parser.eventType
        while (event != XmlPullParser.END_DOCUMENT) {
            if (event == XmlPullParser.START_TAG && localTagName(parser.name) == "rootfile") {
                val fullPath = attrValue(parser, "full-path").trim()
                val mediaType = attrValue(parser, "media-type").trim().lowercase(Locale.ROOT)
                if (fullPath.isNotEmpty()) {
                    if (mediaType == "application/oebps-package+xml") {
                        return fullPath
                    }
                    if (fallback == null) {
                        fallback = fullPath
                    }
                }
            }
            event = parser.next()
        }
        return fallback
    }

    private fun parseOpf(opfBytes: ByteArray, fallbackTitle: String): OpfData {
        val parser = newXmlPullParser(EpubHtml.decodeBytes(opfBytes))

        var title = ""
        val creators = mutableListOf<String>()
        val subjects = mutableListOf<String>()
        var lang = ""
        var annotation = ""
        var series = ""
        var seriesIndex = 0
        var coverId = ""

        val manifestById = LinkedHashMap<String, OpfItem>()
        var navItem: OpfItem? = null
        var ncxItem: OpfItem? = null
        var coverItem: OpfItem? = null
        var spineTocId = ""
        val spineIdRefs = mutableListOf<String>()

        var inMetadata = false
        var inManifest = false
        var inSpine = false

        var event = parser.eventType
        while (event != XmlPullParser.END_DOCUMENT) {
            when (event) {
                XmlPullParser.START_TAG -> {
                    when (val tag = localTagName(parser.name)) {
                        "metadata" -> inMetadata = true
                        "manifest" -> inManifest = true
                        "spine" -> {
                            inSpine = true
                            spineTocId = attrValue(parser, "toc").trim()
                        }
                        else -> when {
                            inMetadata -> when (tag) {
                                "title" -> {
                                    val t = joinWhitespace(readElementText(parser))
                                    if (title.isEmpty() && t.isNotEmpty()) title = t
                                }
                                "creator" -> {
                                    val c = joinWhitespace(readElementText(parser))
                                    if (c.isNotEmpty()) creators.add(c)
                                }
                                "subject" -> {
                                    val s = joinWhitespace(readElementText(parser))
                                    if (s.isNotEmpty()) subjects.add(s)
                                }
                                "language" -> {
                                    val l = joinWhitespace(readElementText(parser))
                                    if (lang.isEmpty() && l.isNotEmpty()) lang = l
                                }
                                "description" -> {
                                    val d = readElementText(parser)
                                    if (annotation.isEmpty() && d.isNotBlank()) {
                                        annotation = joinWhitespace(stripHtmlTags(EpubHtml.decodeEntities(d)))
                                    }
                                }
                                "meta" -> {
                                    val name = attrValue(parser, "name").trim()
                                    val content = attrValue(parser, "content").trim()
                                    val property = attrValue(parser, "property").trim()
                                    val value = readElementText(parser).trim()

                                    when (name.lowercase(Locale.ROOT)) {
                                        "cover" -> if (coverId.isEmpty() && content.isNotEmpty()) coverId = content
                                        "calibre:series" -> if (series.isEmpty() && content.isNotEmpty()) series = content
                                        "calibre:series_index" -> if (seriesIndex == 0) {
                                            parsePositiveInt(content)?.let { seriesIndex = it }
                                        }
                                        "fb2.book-info.sequence" -> if (series.isEmpty() && content.isNotEmpty()) {
                                            val (seqName, seqIdx) = parseFb2SequenceMeta(content)
                                            if (seqName.isNotEmpty()) {
                                                series = seqName
                                                if (seqIdx > 0 && seriesIndex == 0) seriesIndex = seqIdx
                                            }
                                        }
                                    }
                                    if (property.equals("belongs-to-collection", ignoreCase = true) && series.isEmpty() && value.isNotEmpty()) {
                                        series = value
                                    }
                                    if (property.equals("group-position", ignoreCase = true) && seriesIndex == 0) {
                                        parsePositiveInt(value)?.let { seriesIndex = it }
                                    }
                                }
                            }
                            inManifest && tag == "item" -> {
                                val item = OpfItem(
                                    id = attrValue(parser, "id").trim(),
                                    href = attrValue(parser, "href").trim(),
                                    mediaType = attrValue(parser, "media-type").trim(),
                                    properties = attrValue(parser, "properties").trim(),
                                )
                                if (item.id.isNotEmpty()) {
                                    manifestById[item.id] = item
                                    val propTokens = item.properties.lowercase(Locale.ROOT).split(Regex("\\s+"))
                                    if ("nav" in propTokens && navItem == null) {
                                        navItem = item
                                    }
                                    if ("cover-image" in propTokens && coverItem == null) {
                                        coverItem = item
                                    }
                                    if (item.mediaType.equals("application/x-dtbncx+xml", ignoreCase = true)) {
                                        ncxItem = item
                                    }
                                }
                            }
                            inSpine && tag == "itemref" -> {
                                val idref = attrValue(parser, "idref").trim()
                                if (idref.isNotEmpty()) spineIdRefs.add(idref)
                            }
                        }
                    }
                }
                XmlPullParser.END_TAG -> {
                    when (localTagName(parser.name)) {
                        "metadata" -> inMetadata = false
                        "manifest" -> inManifest = false
                        "spine" -> inSpine = false
                    }
                }
            }
            event = parser.next()
        }

        if (ncxItem == null && spineTocId.isNotEmpty()) {
            ncxItem = manifestById[spineTocId]
        }
        if (coverItem == null && coverId.isNotEmpty()) {
            coverItem = manifestById[coverId]
        }

        return OpfData(
            title = title.ifEmpty { fallbackTitle }.ifEmpty { "Без названия" },
            author = creators.joinToString(", ").ifEmpty { "Неизвестный автор" },
            series = series,
            seriesIndex = seriesIndex,
            lang = lang,
            genres = subjects,
            annotation = annotation,
            coverId = coverId,
            manifestById = manifestById,
            navItem = navItem,
            ncxItem = ncxItem,
            coverItem = coverItem,
            spineIdRefs = spineIdRefs,
        )
    }

    private fun extractCoverAsset(
        opf: OpfData,
        opfDir: String,
        archive: ZipArchiveIndex,
        mediaOutputDir: File?,
    ): AssetInfo? {
        val candidate = opf.coverItem?.takeIf { isImageManifestItem(it) }
            ?: opf.manifestById.values.firstOrNull {
                isImageManifestItem(it) && (it.id.equals("cover", ignoreCase = true) || it.id.equals("cover-image", ignoreCase = true))
            }
            ?: return null

        val coverZipPath = resolveZipPath(opfDir, candidate.href)
        val bytes = archive.readEntry(coverZipPath) ?: return null
        if (bytes.isEmpty()) return null

        val ext = extFromContentType(candidate.mediaType, candidate.href)
        val contentType = candidate.mediaType.ifEmpty { guessImageMime("cover.$ext") }
        val (w, h) = Fb2Parser.extractImageDimensions(bytes)
        val assetId = "cover.$ext"
        val outFile = if (mediaOutputDir != null) {
            if (!mediaOutputDir.exists()) mediaOutputDir.mkdirs()
            File(mediaOutputDir, assetId).also { it.writeBytes(bytes) }
        } else {
            null
        }
        return AssetInfo(
            id = assetId,
            contentType = contentType,
            file = outFile,
            width = w,
            height = h,
            bytes = if (outFile == null) bytes else null,
        )
    }

    private fun isImageManifestItem(item: OpfItem): Boolean {
        val mt = item.mediaType.lowercase(Locale.ROOT)
        if (mt.startsWith("image/")) return true
        val ext = item.href.substringBefore('#').substringBefore('?').substringAfterLast('.', "").lowercase(Locale.ROOT)
        return ext in setOf("jpg", "jpeg", "png", "gif", "webp", "svg")
    }

    private fun extractEpubChapters(
        raw: ByteArray,
        chapterDir: String,
        registry: EpubAssetRegistry,
        startIdx: Int,
    ): List<ParsedChapter> {
        val doc = EpubHtml.parse(raw)
        val body = EpubHtml.findElement(doc, "body") ?: doc
        sanitizeElement(body, chapterDir, registry, inCode = false)

        val headingTitle = extractFirstHeading(body)
        val topNodes = collectSplitBlocks(body)

        val chapters = ArrayList<ParsedChapter>()
        val curHtml = StringBuilder()
        val curPlain = StringBuilder()
        var blockCount = 0
        var chunkIdx = 0

        fun flush() {
            if (curHtml.isEmpty() && chapters.isNotEmpty()) return
            val idx = startIdx + chapters.size
            val id = "ch-$idx"
            val title = if (chunkIdx > 0 && headingTitle.isNotEmpty()) {
                "$headingTitle (ч. ${chunkIdx + 1})"
            } else {
                headingTitle
            }
            val wrapped = """<section class="epub-chapter" id="$id" data-chapter-idx="$idx">$curHtml</section>"""
            chapters.add(
                ParsedChapter(
                    index = idx,
                    id = id,
                    title = title,
                    html = wrapped,
                    plainText = curPlain.toString(),
                    charLength = 0,
                    startChar = 0,
                    startPct = 0.0,
                    endPct = 0.0,
                )
            )
            curHtml.setLength(0)
            curPlain.setLength(0)
            blockCount = 0
            chunkIdx++
        }

        for (node in topNodes) {
            val fragHtml = EpubHtml.renderHtml(node)
            val fragPlain = EpubHtml.plainText(node)

            if (blockCount > 0 && curHtml.length + fragHtml.length > MAX_CHAPTER_HTML_BYTES) {
                flush()
            }
            curHtml.append(fragHtml)
            curPlain.append(fragPlain)
            if (node is EpubHtmlElement || fragPlain.isNotBlank()) {
                blockCount++
            }
        }
        if (curHtml.isNotEmpty() || chapters.isEmpty()) {
            flush()
        }
        return chapters
    }

    private fun collectSplitBlocks(body: EpubHtmlElement): List<EpubHtmlNode> {
        var currentNodes: List<EpubHtmlNode> = body.children
        repeat(3) {
            val nonEmpty = currentNodes.filter { n ->
                n is EpubHtmlElement || (n is EpubHtmlText && n.text.isNotBlank())
            }
            if (nonEmpty.size != 1) return currentNodes
            val single = nonEmpty[0] as? EpubHtmlElement ?: return currentNodes
            val canUnwrap = single.tag in setOf("div", "section", "article", "main") ||
                (single.tag == "span" && hasBlockChild(single))
            if (canUnwrap && single.children.size > 1) {
                currentNodes = single.children
            } else {
                return currentNodes
            }
        }
        return currentNodes
    }

    private fun hasBlockChild(el: EpubHtmlElement): Boolean {
        return el.children.any { child ->
            child is EpubHtmlElement && child.tag in setOf(
                "div", "p", "section", "article", "blockquote", "table", "ul", "ol",
                "h1", "h2", "h3", "h4", "h5", "h6",
            )
        }
    }

    private fun sanitizeElement(
        parent: EpubHtmlElement,
        chapterDir: String,
        registry: EpubAssetRegistry,
        inCode: Boolean,
    ) {
        val it = parent.children.listIterator()
        while (it.hasNext()) {
            when (val child = it.next()) {
                is EpubHtmlText -> {
                    val clean = child.text.replace(RussianHyphenator.SOFT_HYPHEN.toString(), "")
                    child.text = if (inCode) clean else RussianHyphenator.hyphenateSoft(clean)
                }
                is EpubHtmlElement -> {
                    val tag = child.tag
                    if (tag in setOf("script", "style", "link", "iframe", "object", "noscript")) {
                        it.remove()
                        continue
                    }

                    val isSvgImage = tag == "image"
                    val isImg = tag == "img" || isSvgImage
                    var resolvedDims: Pair<Int, Int>? = null
                    var resolvedUrl: String? = null
                    var hasWidth = false
                    var hasHeight = false

                    val filteredAttrs = ArrayList<Pair<String, String>>(child.attrs.size)
                    for ((k, v) in child.attrs) {
                        if (k.startsWith("on")) continue
                        if (k == "href" && v.trim().lowercase(Locale.ROOT).startsWith("javascript:")) continue
                        if (k == "width") hasWidth = true
                        if (k == "height") hasHeight = true

                        if (isImg && (k == "src" || k == "xlink:href" || k == "href")) {
                            val trimmedVal = v.trim()
                            val lowVal = trimmedVal.lowercase(Locale.ROOT)
                            if (
                                trimmedVal.isNotEmpty() &&
                                !lowVal.startsWith("data:") &&
                                !lowVal.startsWith("http://") &&
                                !lowVal.startsWith("https://")
                            ) {
                                val cleanRel = trimmedVal.substringBefore('#').substringBefore('?')
                                val imgZipPath = resolveZipPath(chapterDir, cleanRel)
                                val regResult = registry.register(imgZipPath)
                                if (regResult != null) {
                                    resolvedDims = regResult.second
                                    resolvedUrl = regResult.third
                                    if (!isSvgImage) {
                                        filteredAttrs.add(k to regResult.third)
                                    }
                                    continue
                                }
                            }
                        }
                        if (!isSvgImage) {
                            filteredAttrs.add(k to v)
                        }
                    }

                    if (isSvgImage && resolvedUrl != null) {
                        // Convert SVG <image xlink:href="..."> into standard <img src="..."/> for PaginatorEngine.js
                        val imgEl = EpubHtmlElement("img")
                        imgEl.setAttr("src", resolvedUrl)
                        if (resolvedDims != null && resolvedDims.first > 0 && resolvedDims.second > 0) {
                            imgEl.setAttr("width", resolvedDims.first.toString())
                            imgEl.setAttr("height", resolvedDims.second.toString())
                        }
                        imgEl.setAttr("loading", "lazy")
                        imgEl.setAttr("alt", "")
                        it.set(imgEl)
                        continue
                    }

                    if (tag == "img" && resolvedDims != null) {
                        if (!hasWidth && resolvedDims.first > 0) {
                            filteredAttrs.add("width" to resolvedDims.first.toString())
                        }
                        if (!hasHeight && resolvedDims.second > 0) {
                            filteredAttrs.add("height" to resolvedDims.second.toString())
                        }
                        if (filteredAttrs.none { it.first == "loading" }) {
                            filteredAttrs.add("loading" to "lazy")
                        }
                    }

                    child.attrs.clear()
                    child.attrs.addAll(filteredAttrs)

                    val childInCode = inCode || tag == "code" || tag == "pre"
                    sanitizeElement(child, chapterDir, registry, childInCode)
                }
            }
        }
    }

    private fun extractFirstHeading(body: EpubHtmlElement): String {
        val headingTags = setOf("h1", "h2", "h3", "h4")
        fun walk(el: EpubHtmlElement): String? {
            if (el.tag in headingTags) {
                val txt = joinWhitespace(EpubHtml.plainText(el))
                if (txt.isNotEmpty()) return txt
            }
            for (c in el.children) {
                if (c is EpubHtmlElement) {
                    walk(c)?.let { return it }
                }
            }
            return null
        }
        return walk(body).orEmpty()
    }

    private fun parseNcxToc(
        ncxBytes: ByteArray,
        ncxDir: String,
        spineMap: Map<String, Int>,
    ): List<TocItem> {
        val parser = newXmlPullParser(EpubHtml.decodeBytes(ncxBytes))
        val out = mutableListOf<TocItem>()

        data class PendingNavPoint(
            var title: String = "",
            var src: String = "",
            val level: Int,
            var emitted: Boolean = false,
        )

        val stack = ArrayList<PendingNavPoint>()
        var inNavMap = false
        var inNavLabel = false

        fun flushIfReady(np: PendingNavPoint) {
            if (np.emitted) return
            np.emitted = true
            val title = np.title.trim()
            if (title.isEmpty()) return
            val chIdx = resolveTocChapterIdx(ncxDir, np.src, spineMap)
            out.add(
                TocItem(
                    id = "ch-$chIdx",
                    title = title,
                    level = np.level,
                    chapterIdx = chIdx,
                )
            )
        }

        var event = parser.eventType
        while (event != XmlPullParser.END_DOCUMENT) {
            when (event) {
                XmlPullParser.START_TAG -> {
                    when (localTagName(parser.name)) {
                        "navmap" -> inNavMap = true
                        "navpoint" -> if (inNavMap) {
                            stack.lastOrNull()?.let { flushIfReady(it) }
                            stack.add(PendingNavPoint(level = stack.size))
                        }
                        "navlabel" -> if (stack.isNotEmpty()) inNavLabel = true
                        "text" -> if (inNavLabel && stack.isNotEmpty()) {
                            val t = joinWhitespace(readElementText(parser))
                            if (stack.last().title.isEmpty() && t.isNotEmpty()) {
                                stack.last().title = t
                            }
                        }
                        "content" -> if (stack.isNotEmpty()) {
                            val src = attrValue(parser, "src").trim()
                            if (stack.last().src.isEmpty() && src.isNotEmpty()) {
                                stack.last().src = src
                            }
                        }
                    }
                }
                XmlPullParser.END_TAG -> {
                    when (localTagName(parser.name)) {
                        "navmap" -> inNavMap = false
                        "navlabel" -> inNavLabel = false
                        "navpoint" -> if (stack.isNotEmpty()) {
                            val np = stack.removeAt(stack.lastIndex)
                            flushIfReady(np)
                        }
                    }
                }
            }
            event = parser.next()
        }
        return out
    }

    private fun parseEpub3Nav(
        navBytes: ByteArray,
        navDir: String,
        spineMap: Map<String, Int>,
    ): List<TocItem> {
        val doc = EpubHtml.parse(navBytes)
        val navElements = EpubHtml.findAllElements(doc, "nav")
        val tocNav = navElements.firstOrNull { nav ->
            val epubType = nav.attr("epub:type").lowercase(Locale.ROOT)
            val type = nav.attr("type").lowercase(Locale.ROOT)
            epubType.split(Regex("\\s+")).contains("toc") || type.split(Regex("\\s+")).contains("toc")
        }
        val rootNode: EpubHtmlNode = tocNav ?: doc

        val out = mutableListOf<TocItem>()
        fun walk(node: EpubHtmlNode, level: Int) {
            if (node !is EpubHtmlElement) return
            if (node.tag == "a") {
                val href = node.attr("href").trim()
                val title = joinWhitespace(EpubHtml.plainText(node))
                if (href.isNotEmpty() && title.isNotEmpty()) {
                    val chIdx = resolveTocChapterIdx(navDir, href, spineMap)
                    out.add(
                        TocItem(
                            id = "ch-$chIdx",
                            title = title,
                            level = maxOf(0, level),
                            chapterIdx = chIdx,
                        )
                    )
                }
                return
            }
            val nextLevel = if (node.tag == "ol" || node.tag == "ul") level + 1 else level
            for (c in node.children) {
                walk(c, nextLevel)
            }
        }
        walk(rootNode, -1)
        return out
    }

    private fun resolveTocChapterIdx(baseDir: String, rawHref: String, spineMap: Map<String, Int>): Int {
        val src = rawHref.substringBefore('#').trim()
        if (src.isEmpty()) return 0
        val zipPath = resolveZipPath(baseDir, src)
        spineMap[zipPath]?.let { return it }
        val unescaped = unescapePath(zipPath)
        spineMap[unescaped]?.let { return it }
        spineMap[zipPath.lowercase(Locale.ROOT)]?.let { return it }
        spineMap[unescaped.lowercase(Locale.ROOT)]?.let { return it }
        return 0
    }

    private fun buildExcerpt(chapters: List<ParsedChapter>, maxChars: Int): String {
        val sb = StringBuilder()
        for (ch in chapters) {
            val t = joinWhitespace(ch.plainText)
            if (t.isEmpty()) continue
            if (sb.isNotEmpty()) sb.append(' ')
            sb.append(t)
            if (sb.codePointCount(0, sb.length) >= maxChars) {
                return truncateCodePoints(sb.toString(), maxChars)
            }
        }
        return sb.toString()
    }

    private fun truncateCodePoints(s: String, maxCp: Int): String {
        if (s.codePointCount(0, s.length) <= maxCp) return s
        val offset = s.offsetByCodePoints(0, maxCp)
        return s.substring(0, offset)
    }

    private fun parsePositiveInt(raw: String): Int? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return null
        return trimmed.toIntOrNull() ?: trimmed.toDoubleOrNull()?.toInt()
    }

    private fun parseFb2SequenceMeta(content: String): Pair<String, Int> {
        val parts = content.split(';')
        val name = parts.firstOrNull()?.trim().orEmpty()
        var idx = 0
        for (p in parts.drop(1)) {
            val trimmed = p.trim()
            if (trimmed.lowercase(Locale.ROOT).startsWith("number=")) {
                parsePositiveInt(trimmed.substring("number=".length))?.let { idx = it }
            }
        }
        return name to idx
    }

    private fun newXmlPullParser(xmlText: String): XmlPullParser {
        val sanitized = xmlText.trimStart('\uFEFF')
        val factory = XmlPullParserFactory.newInstance().apply {
            isNamespaceAware = false
        }
        return factory.newPullParser().apply {
            setInput(StringReader(sanitized))
        }
    }

    private fun readElementText(parser: XmlPullParser): String {
        val sb = StringBuilder()
        var depth = 1
        while (depth > 0) {
            val event = parser.next()
            if (event == XmlPullParser.END_DOCUMENT) break
            when (event) {
                XmlPullParser.START_TAG -> depth++
                XmlPullParser.END_TAG -> depth--
                XmlPullParser.TEXT, XmlPullParser.CDSECT -> sb.append(parser.text.orEmpty())
            }
        }
        return sb.toString()
    }

    private fun stripHtmlTags(raw: String): String {
        return raw.replace(Regex("<[^>]+>"), " ")
    }

    private fun localTagName(raw: String?): String {
        if (raw.isNullOrEmpty()) return ""
        val colon = raw.indexOf(':')
        return (if (colon >= 0) raw.substring(colon + 1) else raw).lowercase(Locale.ROOT)
    }

    private fun attrValue(parser: XmlPullParser, localName: String): String {
        for (i in 0 until parser.attributeCount) {
            if (localTagName(parser.getAttributeName(i)) == localName) {
                return parser.getAttributeValue(i).orEmpty()
            }
        }
        return ""
    }

    private fun joinWhitespace(s: String): String {
        return s.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ")
    }

    internal fun resolveZipPath(baseDir: String, rel: String): String {
        val cleanRel = rel.replace('\\', '/').trim()
        if (cleanRel.startsWith("/")) {
            return normalizeZipPath(cleanRel)
        }
        val combined = if (baseDir.isEmpty() || baseDir == ".") cleanRel else "$baseDir/$cleanRel"
        return normalizeZipPath(combined)
    }

    internal fun normalizeZipPath(raw: String): String {
        val normalized = raw.replace('\\', '/').trim().trimStart('/')
        if (normalized.isEmpty()) return ""
        val parts = ArrayList<String>()
        for (seg in normalized.split('/')) {
            when (seg) {
                "", "." -> Unit
                ".." -> if (parts.isNotEmpty()) parts.removeAt(parts.lastIndex)
                else -> parts.add(seg)
            }
        }
        return parts.joinToString("/")
    }

    private fun parentDir(zipPath: String): String {
        val idx = zipPath.lastIndexOf('/')
        return if (idx > 0) zipPath.substring(0, idx) else ""
    }

    internal fun unescapePath(path: String): String {
        if (path.indexOf('%') < 0) return path
        val bytes = ByteArrayOutputStream(path.length)
        var i = 0
        while (i < path.length) {
            val ch = path[i]
            if (ch == '%' && i + 2 < path.length) {
                val hex = path.substring(i + 1, i + 3)
                val b = hex.toIntOrNull(16)
                if (b != null) {
                    bytes.write(b)
                    i += 3
                    continue
                }
            }
            val utf = ch.toString().toByteArray(StandardCharsets.UTF_8)
            bytes.write(utf)
            i++
        }
        return bytes.toString(StandardCharsets.UTF_8.name())
    }

    private fun assetUrl(bookId: Long, assetId: String): String {
        return "https://appassets.androidplatform.net/book-media/$bookId/$assetId"
    }

    private fun guessImageMime(path: String): String {
        val ext = path.substringBefore('#').substringBefore('?').substringAfterLast('.', "").lowercase(Locale.ROOT)
        return when (ext) {
            "png" -> "image/png"
            "gif" -> "image/gif"
            "webp" -> "image/webp"
            "svg" -> "image/svg+xml"
            else -> "image/jpeg"
        }
    }

    private fun extFromContentType(ct: String, fallbackName: String): String {
        val lower = ct.lowercase(Locale.ROOT)
        return when {
            lower.contains("png") -> "png"
            lower.contains("gif") -> "gif"
            lower.contains("webp") -> "webp"
            lower.contains("svg") -> "svg"
            lower.contains("jpeg") || lower.contains("jpg") -> "jpg"
            else -> {
                val ext = fallbackName.substringBefore('#').substringBefore('?')
                    .substringAfterLast('.', "").lowercase(Locale.ROOT)
                ext.takeIf { it.length in 1..4 } ?: "jpg"
            }
        }
    }
}
