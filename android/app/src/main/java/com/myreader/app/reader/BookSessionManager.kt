package com.myreader.app.reader

import android.util.LruCache
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.parser.BookParser
import com.myreader.app.parser.FootnoteContent
import com.myreader.app.parser.ParsedBook
import com.myreader.app.parser.ParsedChapter
import kotlinx.serialization.Serializable
import java.io.File
import java.net.URLEncoder
import java.nio.charset.StandardCharsets

@Serializable
data class CustomFontInfo(
    val name: String,
    val family: String,
    val fileName: String,
    val url: String,
    val format: String,
)

data class SearchMatch(
    val chapterIdx: Int,
    val chapterTitle: String,
    val charOffset: Int,
    val selector: TextQuoteSelector,
    val snippet: String,
    val matchText: String,
)

/**
 * Keeps an in-memory LRU cache of up to 2 parsed books so chapter switching,
 * footnote lookup, and in-book search stay instant without re-parsing XML.
 */
class BookSessionManager(
    private val storage: AppStorage,
) {
    private val cache = object : LruCache<Long, ParsedBook>(MAX_CACHED_BOOKS) {}

    @Volatile
    var activeBookId: Long? = null

    @Synchronized
    fun openBook(bookId: Long, file: File): ParsedBook {
        cache.get(bookId)?.let { return it }
        val parsed = BookParser.parseFile(
            file = file,
            bookId = bookId,
            mediaOutputDir = storage.bookMediaDir(bookId),
        )
        cache.put(bookId, parsed)
        return parsed
    }

    @Synchronized
    fun getCachedBook(bookId: Long): ParsedBook? = cache.get(bookId)

    @Synchronized
    fun getChapter(bookId: Long, chapterIdx: Int): ParsedChapter? {
        val book = cache.get(bookId) ?: return null
        return book.chapters.getOrNull(chapterIdx)
    }

    @Synchronized
    fun getFootnote(bookId: Long, noteId: String): FootnoteContent? {
        val book = cache.get(bookId) ?: return null
        val cleanId = noteId.trim().removePrefix("#")
        if (cleanId.isEmpty()) return null
        return book.notes[cleanId]
    }

    @Synchronized
    fun searchInBook(bookId: Long, query: String, maxResults: Int = 50): List<SearchMatch> {
        val needle = query.trim()
        if (needle.isEmpty()) return emptyList()
        val book = cache.get(bookId) ?: return emptyList()

        val results = mutableListOf<SearchMatch>()
        for (ch in book.chapters) {
            val text = ch.plainText
            var startIdx = 0
            while (results.size < maxResults) {
                val found = text.indexOf(needle, startIdx, ignoreCase = true)
                if (found < 0) break

                val charOffset = text.codePointCount(0, found)
                val prefixStart = (found - 24).coerceAtLeast(0)
                val anchorEnd = (found + 48).coerceAtMost(text.length)
                val suffixEnd = (anchorEnd + 24).coerceAtMost(text.length)

                val snippetStart = (found - 36).coerceAtLeast(0)
                val snippetEnd = (found + needle.length + 36).coerceAtMost(text.length)

                results.add(
                    SearchMatch(
                        chapterIdx = ch.index,
                        chapterTitle = ch.title,
                        charOffset = charOffset,
                        selector = TextQuoteSelector(
                            prefix = text.substring(prefixStart, found),
                            anchor = text.substring(found, anchorEnd),
                            suffix = text.substring(anchorEnd, suffixEnd),
                        ),
                        snippet = text.substring(snippetStart, snippetEnd).replace('\n', ' '),
                        matchText = text.substring(found, found + needle.length),
                    )
                )
                startIdx = found + needle.length.coerceAtLeast(1)
            }
            if (results.size >= maxResults) break
        }
        return results
    }

    fun listCustomFonts(): List<CustomFontInfo> {
        val dir = storage.fontsDir
        if (!dir.exists() || !dir.isDirectory) return emptyList()
        val files = dir.listFiles() ?: return emptyList()
        return files
            .filter { it.isFile }
            .mapNotNull { file ->
                val ext = file.extension.lowercase()
                val fmt = when (ext) {
                    "ttf" -> "truetype"
                    "otf" -> "opentype"
                    "woff2" -> "woff2"
                    else -> return@mapNotNull null
                }
                val baseName = file.nameWithoutExtension
                val encodedName = URLEncoder.encode(file.name, StandardCharsets.UTF_8.name())
                    .replace("+", "%20")
                CustomFontInfo(
                    name = baseName,
                    family = baseName,
                    fileName = file.name,
                    url = "https://appassets.androidplatform.net/fonts/$encodedName",
                    format = fmt,
                )
            }
            .sortedBy { it.name.lowercase() }
    }

    @Synchronized
    fun evictBook(bookId: Long) {
        cache.remove(bookId)
    }

    @Synchronized
    fun trimMemory(keepBookId: Long? = null) {
        if (keepBookId == null) {
            cache.evictAll()
            return
        }
        val active = cache.get(keepBookId)
        cache.evictAll()
        if (active != null) {
            cache.put(keepBookId, active)
        }
    }

    @Synchronized
    fun clearCache() {
        cache.evictAll()
    }

    companion object {
        private const val MAX_CACHED_BOOKS = 2
    }
}
