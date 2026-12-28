package com.myreader.app.parser

import com.myreader.app.parser.hyphen.RussianHyphenator
import org.xmlpull.v1.XmlPullParser
import org.xmlpull.v1.XmlPullParserFactory
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.util.Base64
import java.util.zip.ZipFile

/**
 * Streaming FB2 / FB2.ZIP parser with parity to desktop `internal/parser/fb2.go`:
 * - Cyrillic charset auto-detection & broken XML header recovery
 * - Title-only parent section merging & splitting of oversized (>150 KB) sections
 * - Footnote extraction (`<body name="notes">` or secondary bodies)
 * - Streaming `<binary>` decoding straight to disk when [mediaOutputDir] is provided
 * - Russian Knuth-Liang soft hyphenation (`&shy;`) in HTML while keeping `plainText` clean
 */
object Fb2Parser {

    const val MAX_CHAPTER_HTML_BYTES = 150 * 1024
    private const val IMG_PLACEHOLDER_PREFIX = "[[FB2IMG:"
    private const val IMG_PLACEHOLDER_SUFFIX = "]]"

    private data class BinaryEntry(
        val contentType: String,
        val file: File?,
        val bytes: ByteArray?,
        val width: Int,
        val height: Int,
    )

    private data class Fb2Block(
        val html: String,
        val plainText: String,
        val isTitle: Boolean = false,
        val sourceId: String = "",
    )

    private data class Fb2TocAnchor(
        val title: String,
        val level: Int,
    )

    private data class Fb2Section(
        val sourceId: String = "",
        var title: String = "",
        val tocLevel: Int = 0,
        var hasToc: Boolean = false,
        val isNotes: Boolean = false,
        val blocks: MutableList<Fb2Block> = mutableListOf(),
        val extraTocs: MutableList<Fb2TocAnchor> = mutableListOf(),
    )

    fun parseFile(
        file: File,
        bookId: Long = 0L,
        mediaOutputDir: File? = null,
    ): ParsedBook {
        val format = FileHasher.detectFormat(file.name)
        return if (format == "fb2.zip") {
            ZipFile(file).use { zip ->
                val entries = zip.entries()
                while (entries.hasMoreElements()) {
                    val entry = entries.nextElement()
                    if (!entry.isDirectory && entry.name.lowercase().endsWith(".fb2")) {
                        val baseName = entry.name.substringAfterLast('/').substringAfterLast('\\')
                        val fallbackTitle = baseName.substringBeforeLast('.')
                        return zip.getInputStream(entry).buffered(32 * 1024).use { stream ->
                            parseStream(
                                input = stream,
                                fallbackTitle = fallbackTitle.ifEmpty { file.nameWithoutExtension },
                                format = "fb2.zip",
                                bookId = bookId,
                                mediaOutputDir = mediaOutputDir,
                            )
                        }
                    }
                }
                throw IllegalArgumentException("No .fb2 entry found inside ${file.name}")
            }
        } else {
            file.inputStream().buffered(32 * 1024).use { stream ->
                parseStream(
                    input = stream,
                    fallbackTitle = file.nameWithoutExtension,
                    format = "fb2",
                    bookId = bookId,
                    mediaOutputDir = mediaOutputDir,
                )
            }
        }
    }

    fun parseStream(
        input: InputStream,
        fallbackTitle: String,
        format: String = "fb2",
        bookId: Long = 0L,
        mediaOutputDir: File? = null,
    ): ParsedBook {
        if (mediaOutputDir != null && !mediaOutputDir.exists()) {
            mediaOutputDir.mkdirs()
        }

        val reader = Fb2EncodingDetector.openXmlReader(input)
        val factory = XmlPullParserFactory.newInstance().apply {
            isNamespaceAware = false
        }
        val parser = factory.newPullParser()
        parser.setInput(reader)

        var title = ""
        val authors = mutableListOf<String>()
        val genres = mutableListOf<String>()
        var series = ""
        var seriesIndex = 0
        var lang = ""
        var annotation = ""
        var coverId = ""
        var excerpt = ""

        var inDescription = false
        var inTitleInfo = false
        var inAuthor = false
        var inCoverpage = false
        var bodyCount = 0
        var authorFirst = ""
        var authorMiddle = ""
        var authorLast = ""
        var authorNick = ""

        val rawSections = mutableListOf<Fb2Section>()
        val binaries = LinkedHashMap<String, BinaryEntry>()
        var binarySeq = 0

        var event = parser.eventType
        while (event != XmlPullParser.END_DOCUMENT) {
            when (event) {
                XmlPullParser.START_TAG -> {
                    val name = localTagName(parser.name)
                    if (name == "binary") {
                        val id = attrValue(parser, "id")
                        val ct = attrValue(parser, "content-type")
                        val decoded = decodeBinaryElement(parser)
                        if (id.isNotEmpty() && decoded.isNotEmpty()) {
                            binarySeq++
                            val (w, h) = extractImageDimensions(decoded)
                            val ext = extFromContentType(ct, id)
                            val outFile = if (mediaOutputDir != null) {
                                File(mediaOutputDir, "bin_${binarySeq}.$ext").also { f ->
                                    f.writeBytes(decoded)
                                }
                            } else {
                                null
                            }
                            binaries[id] = BinaryEntry(
                                contentType = ct,
                                file = outFile,
                                bytes = if (outFile == null) decoded else null,
                                width = w,
                                height = h,
                            )
                        }
                        event = parser.next()
                        continue
                    }

                    if (name == "description") {
                        inDescription = true
                        event = parser.next()
                        continue
                    }

                    if (inDescription) {
                        when (name) {
                            "title-info" -> inTitleInfo = true
                            "author" -> if (inTitleInfo) {
                                inAuthor = true
                                authorFirst = ""
                                authorMiddle = ""
                                authorLast = ""
                                authorNick = ""
                            }
                            "book-title" -> if (inTitleInfo) {
                                val text = readElementPlainText(parser).trim()
                                if (title.isEmpty() && text.isNotEmpty()) title = text
                            }
                            "first-name" -> if (inAuthor) authorFirst = readElementPlainText(parser).trim()
                            "middle-name" -> if (inAuthor) authorMiddle = readElementPlainText(parser).trim()
                            "last-name" -> if (inAuthor) authorLast = readElementPlainText(parser).trim()
                            "nickname" -> if (inAuthor) authorNick = readElementPlainText(parser).trim()
                            "genre" -> if (inTitleInfo) {
                                val g = joinWhitespace(readElementPlainText(parser))
                                if (g.isNotEmpty()) genres.add(g)
                            }
                            "lang" -> if (inTitleInfo) {
                                val l = joinWhitespace(readElementPlainText(parser))
                                if (lang.isEmpty() && l.isNotEmpty()) lang = l
                            }
                            "annotation" -> if (inTitleInfo && annotation.isEmpty()) {
                                annotation = joinWhitespace(readElementPlainText(parser))
                            }
                            "sequence" -> if (inTitleInfo && series.isEmpty()) {
                                series = attrValue(parser, "name").trim()
                                val numRaw = attrValue(parser, "number").trim()
                                val parsedIdx = numRaw.toIntOrNull() ?: numRaw.toDoubleOrNull()?.toInt()
                                if (parsedIdx != null && parsedIdx > 0) {
                                    seriesIndex = parsedIdx
                                }
                            }
                            "coverpage" -> if (inTitleInfo) inCoverpage = true
                            "image" -> if (inCoverpage && coverId.isEmpty()) {
                                val href = attrValue(parser, "href")
                                if (href.isNotEmpty()) coverId = href.removePrefix("#")
                            }
                        }
                        event = parser.next()
                        continue
                    }

                    if (name == "body") {
                        bodyCount++
                        val bodyName = attrValue(parser, "name").trim().lowercase()
                        val isNotes = bodyCount > 1 || bodyName == "notes"
                        val beforeCount = rawSections.size
                        parseContainer(
                            parser = parser,
                            endTag = "body",
                            level = -1,
                            isNotes = isNotes,
                            out = rawSections,
                            secId = attrValue(parser, "id"),
                        )
                        if (!isNotes && excerpt.isEmpty()) {
                            excerpt = extractExcerptFromSections(rawSections.subList(beforeCount, rawSections.size), 800)
                        }
                    }
                }

                XmlPullParser.END_TAG -> {
                    val name = localTagName(parser.name)
                    when {
                        name == "description" -> inDescription = false
                        inDescription -> when (name) {
                            "title-info" -> inTitleInfo = false
                            "author" -> if (inAuthor) {
                                inAuthor = false
                                val full = listOf(authorFirst, authorMiddle, authorLast)
                                    .map { it.trim() }
                                    .filter { it.isNotEmpty() }
                                    .joinToString(" ")
                                    .ifEmpty { authorNick.trim() }
                                if (full.isNotEmpty()) authors.add(full)
                            }
                            "coverpage" -> inCoverpage = false
                        }
                    }
                }
            }
            event = parser.next()
        }

        val finalTitle = title.ifEmpty { fallbackTitle }.ifEmpty { "Без названия" }
        val finalAuthor = authors.joinToString(", ").ifEmpty { "Неизвестный автор" }

        val coverAsset = coverId.takeIf { it.isNotEmpty() }?.let { cid ->
            binaries[cid]?.let { bin ->
                val ext = extFromContentType(bin.contentType, cid)
                AssetInfo(
                    id = "cover.$ext",
                    contentType = bin.contentType.ifEmpty { guessImageMime("cover.$ext") },
                    file = bin.file,
                    width = bin.width,
                    height = bin.height,
                    bytes = bin.bytes,
                )
            }
        }

        val mergedSections = mergeTitleOnlySections(rawSections)
        val toc = mutableListOf<TocItem>()
        val notes = LinkedHashMap<String, FootnoteContent>()
        val rawChapters = buildChapters(finalTitle, mergedSections, toc, notes)

        val assets = LinkedHashMap<String, AssetInfo>()
        val resolvedChapters = resolveImages(
            chapters = rawChapters,
            notes = notes,
            binaries = binaries,
            assets = assets,
            bookId = bookId,
        )

        var runningChars = 0
        val chaptersWithOffsets = resolvedChapters.map { ch ->
            val len = ch.plainText.codePointCount(0, ch.plainText.length)
            val start = runningChars
            runningChars += len
            ch to Pair(start, len)
        }

        val totalChars = runningChars
        val finalChapters = chaptersWithOffsets.map { (ch, bounds) ->
            val (startChar, charLen) = bounds
            val startPct = if (totalChars > 0) startChar.toDouble() * 100.0 / totalChars else 0.0
            val endPct = if (totalChars > 0) (startChar + charLen).toDouble() * 100.0 / totalChars else 100.0
            ch.copy(
                charLength = charLen,
                startChar = startChar,
                startPct = startPct,
                endPct = endPct,
            )
        }

        return ParsedBook(
            title = finalTitle,
            author = finalAuthor,
            series = series,
            seriesIndex = seriesIndex,
            lang = lang,
            genres = genres,
            annotation = annotation,
            excerpt = excerpt,
            format = format,
            coverAsset = coverAsset,
            chapters = finalChapters,
            toc = toc,
            notes = notes,
            assets = assets,
            totalChars = totalChars,
        )
    }

    private fun parseContainer(
        parser: XmlPullParser,
        endTag: String,
        level: Int,
        isNotes: Boolean,
        out: MutableList<Fb2Section>,
        secId: String,
    ) {
        var cur = Fb2Section(
            sourceId = secId,
            tocLevel = maxOf(0, level),
            isNotes = isNotes,
        )
        if (level >= 0 && secId.isNotEmpty()) {
            cur.blocks.add(Fb2Block(html = """<span class="fb2-anchor" id="${escapeHtml(secId)}"></span>""", plainText = ""))
        }

        fun flushCurrent() {
            if (cur.blocks.isEmpty()) return
            out.add(cur)
            cur = Fb2Section(
                tocLevel = maxOf(0, level),
                isNotes = isNotes,
            )
        }

        var event = parser.next()
        while (event != XmlPullParser.END_DOCUMENT) {
            when (event) {
                XmlPullParser.START_TAG -> {
                    val name = localTagName(parser.name)
                    when (name) {
                        "section" -> {
                            flushCurrent()
                            val childId = attrValue(parser, "id")
                            parseContainer(
                                parser = parser,
                                endTag = "section",
                                level = level + 1,
                                isNotes = isNotes,
                                out = out,
                                secId = childId,
                            )
                        }
                        "title" -> {
                            val (blk, heading) = parseTitleElement(parser, level)
                            if (cur.title.isEmpty() && heading.isNotEmpty()) {
                                cur.title = heading
                                if (level >= 0) cur.hasToc = true
                            }
                            if (blk != null) cur.blocks.add(blk)
                        }
                        else -> {
                            val blk = parseBlockElement(parser)
                            if (blk.html.isNotEmpty() || blk.plainText.isNotEmpty()) {
                                cur.blocks.add(blk)
                            }
                        }
                    }
                }
                XmlPullParser.END_TAG -> {
                    if (localTagName(parser.name) == endTag) {
                        flushCurrent()
                        return
                    }
                }
                XmlPullParser.TEXT, XmlPullParser.CDSECT -> {
                    val txt = parser.text?.trim().orEmpty()
                    if (txt.isNotEmpty()) {
                        val clean = txt.replace(RussianHyphenator.SOFT_HYPHEN.toString(), "")
                        cur.blocks.add(
                            Fb2Block(
                                html = "<p>${hyphenateHtml(clean)}</p>",
                                plainText = clean,
                            )
                        )
                    }
                }
            }
            event = parser.next()
        }
        flushCurrent()
    }

    private fun parseTitleElement(parser: XmlPullParser, level: Int): Pair<Fb2Block?, String> {
        val hLevel = (level + 1).coerceIn(1, 4)
        val htmlBuf = StringBuilder("<h$hLevel class=\"fb2-title\">")
        val plainBuf = StringBuilder()
        val titleTextBuf = StringBuilder()

        var depth = 1
        var needSpace = false
        while (depth > 0) {
            val event = parser.next()
            if (event == XmlPullParser.END_DOCUMENT) break
            when (event) {
                XmlPullParser.START_TAG -> {
                    depth++
                    val name = localTagName(parser.name)
                    when {
                        name == "p" || name == "v" -> {
                            if (titleTextBuf.isNotEmpty()) needSpace = true
                        }
                        name == "empty-line" -> htmlBuf.append("<br/>")
                        else -> inlineOpenTag(parser, name)?.let { htmlBuf.append(it) }
                    }
                }
                XmlPullParser.END_TAG -> {
                    depth--
                    if (depth == 0) break
                    val name = localTagName(parser.name)
                    if (name == "p" || name == "v") {
                        if (needSpace) {
                            htmlBuf.append(' ')
                            plainBuf.append(' ')
                        }
                        needSpace = true
                    } else {
                        inlineCloseTag(name)?.let { htmlBuf.append(it) }
                    }
                }
                XmlPullParser.TEXT, XmlPullParser.CDSECT -> {
                    val raw = parser.text.orEmpty().replace(RussianHyphenator.SOFT_HYPHEN.toString(), "")
                    if (needSpace && raw.isNotBlank() && titleTextBuf.isNotEmpty()) {
                        htmlBuf.append(' ')
                        plainBuf.append(' ')
                        titleTextBuf.append(' ')
                        needSpace = false
                    }
                    titleTextBuf.append(raw)
                    plainBuf.append(raw)
                    htmlBuf.append(hyphenateHtml(raw))
                }
            }
        }

        htmlBuf.append("</h$hLevel>")
        val heading = joinWhitespace(titleTextBuf.toString())
        if (heading.isEmpty()) return null to ""
        return Fb2Block(
            html = htmlBuf.toString(),
            plainText = plainBuf.toString(),
            isTitle = true,
        ) to heading
    }

    private fun parseBlockElement(parser: XmlPullParser): Fb2Block {
        val htmlBuf = StringBuilder()
        val plainBuf = StringBuilder()
        val stack = ArrayList<String>()
        var codeDepth = 0
        val startId = attrValue(parser, "id")

        fun emitOpen(name: String) {
            val id = attrValue(parser, "id")
            val idAttr = if (id.isNotEmpty()) """ id="${escapeHtml(id)}"""" else ""
            when (name) {
                "p" -> htmlBuf.append("<p$idAttr>")
                "subtitle" -> htmlBuf.append("""<h4 class="fb2-subtitle"$idAttr>""")
                "empty-line" -> htmlBuf.append("""<div class="fb2-empty-line"></div>""")
                "epigraph" -> htmlBuf.append("""<blockquote class="fb2-epigraph"$idAttr>""")
                "cite" -> htmlBuf.append("""<blockquote class="fb2-cite"$idAttr>""")
                "poem" -> htmlBuf.append("""<div class="fb2-poem"$idAttr>""")
                "stanza" -> htmlBuf.append("""<div class="fb2-stanza">""")
                "v" -> htmlBuf.append("""<div class="fb2-verse"$idAttr>""")
                "text-author" -> htmlBuf.append("""<p class="fb2-text-author"$idAttr>""")
                "annotation" -> htmlBuf.append("""<div class="fb2-annotation"$idAttr>""")
                "table" -> htmlBuf.append("""<table class="fb2-table"$idAttr>""")
                "tr" -> htmlBuf.append("<tr>")
                "td" -> htmlBuf.append("<td>")
                "th" -> htmlBuf.append("<th>")
                "image" -> {
                    val href = attrValue(parser, "href").removePrefix("#")
                    if (href.isNotEmpty()) {
                        htmlBuf.append(IMG_PLACEHOLDER_PREFIX).append(href).append(IMG_PLACEHOLDER_SUFFIX)
                    }
                }
                "code" -> {
                    codeDepth++
                    htmlBuf.append("<code>")
                }
                else -> inlineOpenTag(parser, name)?.let { htmlBuf.append(it) }
            }
            stack.add(name)
        }

        fun emitClose(name: String) {
            when (name) {
                "p", "text-author" -> htmlBuf.append("</p>")
                "subtitle" -> htmlBuf.append("</h4>")
                "epigraph", "cite" -> htmlBuf.append("</blockquote>")
                "poem", "stanza", "v", "annotation" -> htmlBuf.append("</div>")
                "table" -> htmlBuf.append("</table>")
                "tr" -> htmlBuf.append("</tr>")
                "td" -> htmlBuf.append("</td>")
                "th" -> htmlBuf.append("</th>")
                "code" -> {
                    if (codeDepth > 0) codeDepth--
                    htmlBuf.append("</code>")
                }
                else -> inlineCloseTag(name)?.let { htmlBuf.append(it) }
            }
        }

        emitOpen(localTagName(parser.name))
        while (stack.isNotEmpty()) {
            val event = parser.next()
            if (event == XmlPullParser.END_DOCUMENT) break
            when (event) {
                XmlPullParser.START_TAG -> emitOpen(localTagName(parser.name))
                XmlPullParser.END_TAG -> {
                    val top = stack.removeAt(stack.lastIndex)
                    emitClose(top)
                }
                XmlPullParser.TEXT, XmlPullParser.CDSECT -> {
                    val raw = parser.text.orEmpty().replace(RussianHyphenator.SOFT_HYPHEN.toString(), "")
                    plainBuf.append(raw)
                    if (codeDepth > 0) {
                        htmlBuf.append(escapeHtml(raw))
                    } else {
                        htmlBuf.append(hyphenateHtml(raw))
                    }
                }
            }
        }

        return Fb2Block(
            html = htmlBuf.toString(),
            plainText = plainBuf.toString(),
            sourceId = startId,
        )
    }

    private fun inlineOpenTag(parser: XmlPullParser, name: String): String? {
        return when (name) {
            "emphasis" -> "<em>"
            "strong" -> "<strong>"
            "strikethrough" -> "<del>"
            "sub" -> "<sub>"
            "sup" -> "<sup>"
            "a" -> {
                val href = attrValue(parser, "href")
                if (href.startsWith("#")) {
                    val noteId = href.removePrefix("#")
                    """<a class="fb2-note-link" href="${escapeHtml(href)}" data-note-id="${escapeHtml(noteId)}">"""
                } else {
                    """<span class="fb2-link">"""
                }
            }
            else -> null
        }
    }

    private fun inlineCloseTag(name: String): String? {
        return when (name) {
            "emphasis" -> "</em>"
            "strong" -> "</strong>"
            "strikethrough" -> "</del>"
            "sub" -> "</sub>"
            "sup" -> "</sup>"
            "a" -> "</a>"
            else -> null
        }
    }

    private fun mergeTitleOnlySections(raw: List<Fb2Section>): List<Fb2Section> {
        if (raw.isEmpty()) return emptyList()
        val out = ArrayList<Fb2Section>(raw.size)
        val pending = mutableListOf<Fb2Section>()

        for (sec in raw) {
            if (isTitleOnlySection(sec)) {
                pending.add(sec)
                continue
            }
            if (pending.isNotEmpty()) {
                val prefixBlocks = mutableListOf<Fb2Block>()
                val extraTocs = mutableListOf<Fb2TocAnchor>()
                for (p in pending) {
                    if (p.hasToc && p.title.isNotEmpty()) {
                        extraTocs.add(Fb2TocAnchor(p.title, p.tocLevel))
                    }
                    prefixBlocks.addAll(p.blocks)
                }
                sec.blocks.addAll(0, prefixBlocks)
                sec.extraTocs.addAll(0, extraTocs)
                pending.clear()
            }
            out.add(sec)
        }
        out.addAll(pending)
        return out
    }

    private fun isTitleOnlySection(sec: Fb2Section): Boolean {
        val hasContent = sec.blocks.any { blk ->
            (!blk.isTitle && blk.plainText.isNotBlank()) ||
                blk.html.contains(IMG_PLACEHOLDER_PREFIX)
        }
        return !hasContent && sec.title.isNotEmpty()
    }

    private fun buildChapters(
        bookTitle: String,
        sections: List<Fb2Section>,
        toc: MutableList<TocItem>,
        notes: MutableMap<String, FootnoteContent>,
    ): List<ParsedChapter> {
        val chapters = mutableListOf<ParsedChapter>()
        for (sec in sections) {
            if (sec.blocks.isEmpty()) continue
            val firstIdx = chapters.size
            val firstId = "ch-$firstIdx"

            for (extra in sec.extraTocs) {
                toc.add(TocItem(id = firstId, title = extra.title, level = extra.level, chapterIdx = firstIdx))
            }
            if (sec.hasToc && sec.title.isNotEmpty()) {
                toc.add(TocItem(id = firstId, title = sec.title, level = sec.tocLevel, chapterIdx = firstIdx))
            }

            val baseTitle = sec.title.ifEmpty {
                when {
                    sec.isNotes -> "Примечания"
                    firstIdx == 0 -> bookTitle
                    else -> "Раздел ${firstIdx + 1}"
                }
            }

            val curHtml = StringBuilder()
            val curPlain = StringBuilder()
            var blockCount = 0
            var onlyTitlesSoFar = true
            var chunkIdx = 0

            fun flushChunk() {
                if (curHtml.isEmpty()) return
                val idx = chapters.size
                val id = "ch-$idx"
                val chTitle = if (chunkIdx > 0) "$baseTitle (ч. ${chunkIdx + 1})" else baseTitle
                val secClass = if (sec.isNotes) "fb2-section fb2-notes" else "fb2-section"
                val wrapped = """<section class="$secClass" id="$id" data-chapter-idx="$idx">$curHtml</section>"""
                chapters.add(
                    ParsedChapter(
                        index = idx,
                        id = id,
                        title = chTitle,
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
                onlyTitlesSoFar = true
                chunkIdx++
            }

            for (blk in sec.blocks) {
                if (blockCount > 0 && !onlyTitlesSoFar && curHtml.length + blk.html.length > MAX_CHAPTER_HTML_BYTES) {
                    flushChunk()
                }
                curHtml.append(blk.html)
                curPlain.append(blk.plainText)
                blockCount++
                if (!blk.isTitle && blk.plainText.isNotBlank()) {
                    onlyTitlesSoFar = false
                }
            }
            flushChunk()

            if (sec.isNotes) {
                registerFootnotes(notes, sec)
            }
        }
        return chapters
    }

    private fun registerFootnotes(notes: MutableMap<String, FootnoteContent>, sec: Fb2Section) {
        val noteHtml = StringBuilder()
        val noteText = StringBuilder()
        for (blk in sec.blocks) {
            if (blk.sourceId.isNotEmpty() && !notes.containsKey(blk.sourceId) && blk.plainText.isNotBlank()) {
                notes[blk.sourceId] = FootnoteContent(
                    id = blk.sourceId,
                    title = sec.title,
                    html = blk.html,
                    text = blk.plainText.trim(),
                )
            }
            if (blk.isTitle || blk.html.startsWith("""<span class="fb2-anchor"""")) continue
            noteHtml.append(blk.html)
            val trimmed = blk.plainText.trim()
            if (trimmed.isNotEmpty()) {
                if (noteText.isNotEmpty()) noteText.append('\n')
                noteText.append(trimmed)
            }
        }
        if (sec.sourceId.isNotEmpty() && (noteHtml.isNotEmpty() || sec.title.isNotEmpty())) {
            notes[sec.sourceId] = FootnoteContent(
                id = sec.sourceId,
                title = sec.title,
                html = noteHtml.toString(),
                text = noteText.toString().trim(),
            )
        }
    }

    private fun resolveImages(
        chapters: List<ParsedChapter>,
        notes: MutableMap<String, FootnoteContent>,
        binaries: Map<String, BinaryEntry>,
        assets: MutableMap<String, AssetInfo>,
        bookId: Long,
    ): List<ParsedChapter> {
        val refToTag = HashMap<String, String>()
        var assetSeq = 0

        fun getOrCreateTag(href: String): String {
            refToTag[href]?.let { return it }
            val bin = binaries[href] ?: return ""
            assetSeq++
            val ext = extFromContentType(bin.contentType, href)
            val assetId = "asset-${assetSeq.toString().padStart(4, '0')}.$ext"
            val ct = bin.contentType.ifEmpty { guessImageMime(assetId) }
            assets[assetId] = AssetInfo(
                id = assetId,
                contentType = ct,
                file = bin.file,
                width = bin.width,
                height = bin.height,
                bytes = bin.bytes,
            )
            val dimAttrs = if (bin.width > 0 && bin.height > 0) {
                """ width="${bin.width}" height="${bin.height}""""
            } else {
                ""
            }
            val url = "https://appassets.androidplatform.net/book-media/$bookId/$assetId"
            val tag = """<figure class="fb2-image"><img src="${escapeHtml(url)}"$dimAttrs alt=""/></figure>"""
            refToTag[href] = tag
            return tag
        }

        fun replacePlaceholders(html: String): String {
            if (!html.contains(IMG_PLACEHOLDER_PREFIX)) return html
            val out = StringBuilder(html.length)
            var idx = 0
            while (idx < html.length) {
                val start = html.indexOf(IMG_PLACEHOLDER_PREFIX, idx)
                if (start < 0) {
                    out.append(html, idx, html.length)
                    break
                }
                out.append(html, idx, start)
                val hrefStart = start + IMG_PLACEHOLDER_PREFIX.length
                val end = html.indexOf(IMG_PLACEHOLDER_SUFFIX, hrefStart)
                if (end < 0) {
                    out.append(html, start, html.length)
                    break
                }
                val href = html.substring(hrefStart, end)
                out.append(getOrCreateTag(href))
                idx = end + IMG_PLACEHOLDER_SUFFIX.length
            }
            return out.toString()
        }

        val updatedChapters = chapters.map { ch ->
            val replaced = replacePlaceholders(ch.html)
            if (replaced == ch.html) ch else ch.copy(html = replaced)
        }
        for ((id, note) in notes.toMap()) {
            val replaced = replacePlaceholders(note.html)
            if (replaced != note.html) {
                notes[id] = note.copy(html = replaced)
            }
        }
        return updatedChapters
    }

    private fun decodeBinaryElement(parser: XmlPullParser): ByteArray {
        val raw = readElementPlainText(parser)
        if (raw.isEmpty()) return ByteArray(0)
        val cleaned = buildString(raw.length) {
            for (ch in raw) {
                if (ch != ' ' && ch != '\n' && ch != '\r' && ch != '\t') append(ch)
            }
        }
        return runCatching { Base64.getDecoder().decode(cleaned) }
            .recoverCatching { Base64.getMimeDecoder().decode(cleaned) }
            .getOrElse { ByteArray(0) }
    }

    private fun readElementPlainText(parser: XmlPullParser): String {
        val sb = StringBuilder()
        var depth = 1
        while (depth > 0) {
            val event = parser.next()
            if (event == XmlPullParser.END_DOCUMENT) break
            when (event) {
                XmlPullParser.START_TAG -> depth++
                XmlPullParser.END_TAG -> {
                    depth--
                    if (depth == 0) break
                }
                XmlPullParser.TEXT, XmlPullParser.CDSECT -> {
                    sb.append(parser.text.orEmpty())
                }
            }
        }
        return sb.toString()
    }

    private fun localTagName(raw: String?): String {
        if (raw.isNullOrEmpty()) return ""
        val colon = raw.indexOf(':')
        return (if (colon >= 0) raw.substring(colon + 1) else raw).lowercase()
    }

    private fun attrValue(parser: XmlPullParser, localName: String): String {
        for (i in 0 until parser.attributeCount) {
            if (localTagName(parser.getAttributeName(i)) == localName) {
                return parser.getAttributeValue(i).orEmpty()
            }
        }
        return ""
    }

    private fun hyphenateHtml(raw: String): String {
        val hyph = RussianHyphenator.hyphenateSoft(raw)
        val escaped = escapeHtml(hyph)
        return if (escaped.indexOf(RussianHyphenator.SOFT_HYPHEN) >= 0) {
            escaped.replace(RussianHyphenator.SOFT_HYPHEN.toString(), RussianHyphenator.SOFT_HYPHEN_ENTITY)
        } else {
            escaped
        }
    }

    private fun escapeHtml(s: String): String {
        if (s.isEmpty()) return s
        val sb = StringBuilder(s.length)
        for (ch in s) {
            when (ch) {
                '&' -> sb.append("&amp;")
                '<' -> sb.append("&lt;")
                '>' -> sb.append("&gt;")
                '"' -> sb.append("&quot;")
                '\'' -> sb.append("&#39;")
                else -> sb.append(ch)
            }
        }
        return sb.toString()
    }

    private fun joinWhitespace(s: String): String {
        return s.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ")
    }

    private fun extractExcerptFromSections(secs: List<Fb2Section>, maxChars: Int): String {
        val sb = StringBuilder()
        for (sec in secs) {
            for (blk in sec.blocks) {
                val txt = joinWhitespace(blk.plainText)
                if (txt.isEmpty()) continue
                if (sb.isNotEmpty()) sb.append(' ')
                sb.append(txt)
                if (sb.length >= maxChars) {
                    return sb.substring(0, maxChars)
                }
            }
        }
        return sb.toString()
    }

    private fun extFromContentType(ct: String, fallbackName: String): String {
        val lower = ct.lowercase()
        return when {
            lower.contains("png") -> "png"
            lower.contains("gif") -> "gif"
            lower.contains("webp") -> "webp"
            lower.contains("svg") -> "svg"
            lower.contains("jpeg") || lower.contains("jpg") -> "jpg"
            else -> {
                val dot = fallbackName.lastIndexOf('.')
                if (dot >= 0 && dot < fallbackName.lastIndex) {
                    fallbackName.substring(dot + 1).lowercase().takeIf { it.length <= 4 } ?: "jpg"
                } else {
                    "jpg"
                }
            }
        }
    }

    private fun guessImageMime(name: String): String {
        return when (name.substringAfterLast('.', "").lowercase()) {
            "png" -> "image/png"
            "gif" -> "image/gif"
            "webp" -> "image/webp"
            "svg" -> "image/svg+xml"
            else -> "image/jpeg"
        }
    }

    internal fun extractImageDimensions(data: ByteArray): Pair<Int, Int> {
        // PNG: signature 89 50 4E 47 0D 0A 1A 0A, IHDR width/height at 16..23
        if (data.size >= 24 &&
            data[0] == 0x89.toByte() && data[1] == 0x50.toByte() &&
            data[2] == 0x4E.toByte() && data[3] == 0x47.toByte()
        ) {
            val w = ((data[16].toInt() and 0xFF) shl 24) or ((data[17].toInt() and 0xFF) shl 16) or
                ((data[18].toInt() and 0xFF) shl 8) or (data[19].toInt() and 0xFF)
            val h = ((data[20].toInt() and 0xFF) shl 24) or ((data[21].toInt() and 0xFF) shl 16) or
                ((data[22].toInt() and 0xFF) shl 8) or (data[23].toInt() and 0xFF)
            if (w > 0 && h > 0) return w to h
        }
        // GIF: GIF87a / GIF89a, width/height little-endian at 6..9
        if (data.size >= 10 &&
            data[0] == 'G'.code.toByte() && data[1] == 'I'.code.toByte() && data[2] == 'F'.code.toByte()
        ) {
            val w = (data[6].toInt() and 0xFF) or ((data[7].toInt() and 0xFF) shl 8)
            val h = (data[8].toInt() and 0xFF) or ((data[9].toInt() and 0xFF) shl 8)
            if (w > 0 && h > 0) return w to h
        }
        // JPEG: SOF0..SOF2 markers (FF C0 / FF C1 / FF C2)
        if (data.size >= 4 && data[0] == 0xFF.toByte() && data[1] == 0xD8.toByte()) {
            var i = 2
            while (i + 3 < data.size) {
                if (data[i] != 0xFF.toByte()) {
                    i++
                    continue
                }
                val marker = data[i + 1].toInt() and 0xFF
                if (marker == 0xD9 || marker == 0xDA) break
                if (marker == 0x00 || marker == 0x01 || marker in 0xD0..0xD7) {
                    i += 2
                    continue
                }
                val segLen = ((data[i + 2].toInt() and 0xFF) shl 8) or (data[i + 3].toInt() and 0xFF)
                if (segLen < 2 || i + 2 + segLen > data.size) break
                if ((marker == 0xC0 || marker == 0xC1 || marker == 0xC2) && i + 8 < data.size) {
                    val h = ((data[i + 5].toInt() and 0xFF) shl 8) or (data[i + 6].toInt() and 0xFF)
                    val w = ((data[i + 7].toInt() and 0xFF) shl 8) or (data[i + 8].toInt() and 0xFF)
                    if (w > 0 && h > 0) return w to h
                }
                i += 2 + segLen
            }
        }
        return 0 to 0
    }
}
