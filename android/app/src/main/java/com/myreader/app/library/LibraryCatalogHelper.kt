package com.myreader.app.library

import com.myreader.app.data.db.BookEntity
import kotlinx.serialization.json.Json

enum class LibraryGroupMode(val label: String) {
    ALL("Все"),
    BY_AUTHOR("Авторы"),
    BY_SERIES("Серии"),
}

data class LibraryFilterState(
    val query: String = "",
    val selectedAuthor: String? = null,
    val selectedSeries: String? = null,
    val includedTags: Set<String> = emptySet(),
    val excludedTags: Set<String> = emptySet(),
    val tagMatchAll: Boolean = true,
) {
    val hasActiveFacets: Boolean
        get() = selectedAuthor != null ||
            selectedSeries != null ||
            includedTags.isNotEmpty() ||
            excludedTags.isNotEmpty()
}

data class BookSubGroup(
    val title: String?,
    val books: List<BookEntity>,
)

data class BookGroup(
    val title: String,
    val books: List<BookEntity>,
    val subGroups: List<BookSubGroup> = listOf(BookSubGroup(title = null, books = books)),
)

data class TagFacetOption(
    val tag: String,
    val totalCount: Int,
    val matchedCount: Int,
    val isAvailable: Boolean,
)

object LibraryCatalogHelper {

    const val NO_SERIES_LABEL = "Вне серий"
    const val UNKNOWN_AUTHOR_LABEL = "Неизвестный автор"

    private val hexRegex = Regex("^#([0-9a-fA-F]{6}|[0-9a-fA-F]{8})$")

    fun parseBookTags(book: BookEntity): List<String> {
        val raw = book.tagsRuJson.trim()
        if (raw.isEmpty() || raw == "[]") return emptyList()
        return runCatching {
            val arr = Json.decodeFromString<List<String>>(raw)
            val seen = HashSet<String>()
            buildList {
                for (item in arr) {
                    val tag = item.trim()
                    if (tag.isNotEmpty()) {
                        val key = tag.lowercase()
                        if (seen.add(key)) add(tag)
                    }
                }
            }
        }.getOrDefault(emptyList())
    }

    fun filterBooks(books: List<BookEntity>, query: String): List<BookEntity> {
        return applyFilters(books, LibraryFilterState(query = query))
    }

    fun applyFilters(books: List<BookEntity>, filter: LibraryFilterState): List<BookEntity> {
        val needle = filter.query.trim().lowercase()
        val hasQuery = needle.isNotEmpty()
        val authorNeedle = filter.selectedAuthor?.trim()?.lowercase()
        val seriesNeedle = filter.selectedSeries?.trim()?.lowercase()
        val incKeys = filter.includedTags.map { it.trim().lowercase() }.filter { it.isNotEmpty() }.toSet()
        val excKeys = filter.excludedTags.map { it.trim().lowercase() }.filter { it.isNotEmpty() }.toSet()

        return books.filter { book ->
            if (hasQuery) {
                val matchesQuery = book.title.lowercase().contains(needle) ||
                    book.author.lowercase().contains(needle) ||
                    book.series.lowercase().contains(needle)
                if (!matchesQuery) return@filter false
            }

            if (authorNeedle != null) {
                val bookAuthor = book.author.trim().ifEmpty { UNKNOWN_AUTHOR_LABEL }.lowercase()
                if (bookAuthor != authorNeedle) return@filter false
            }

            if (seriesNeedle != null) {
                val bookSeries = book.series.trim().ifEmpty { NO_SERIES_LABEL }.lowercase()
                if (bookSeries != seriesNeedle) return@filter false
            }

            if (incKeys.isNotEmpty() || excKeys.isNotEmpty()) {
                val bookTagKeys = parseBookTags(book).map { it.lowercase() }.toSet()
                if (excKeys.any { it in bookTagKeys }) return@filter false
                if (incKeys.isNotEmpty()) {
                    val ok = if (filter.tagMatchAll) {
                        incKeys.all { it in bookTagKeys }
                    } else {
                        incKeys.any { it in bookTagKeys }
                    }
                    if (!ok) return@filter false
                }
            }

            true
        }
    }

    fun extractAuthors(books: List<BookEntity>): List<Pair<String, Int>> {
        if (books.isEmpty()) return emptyList()
        return books
            .groupBy { it.author.trim().ifEmpty { UNKNOWN_AUTHOR_LABEL } }
            .entries
            .map { it.key to it.value.size }
            .sortedWith(
                compareBy<Pair<String, Int>> { it.first == UNKNOWN_AUTHOR_LABEL }
                    .thenBy { it.first.lowercase() },
            )
    }

    fun extractSeries(books: List<BookEntity>): List<Pair<String, Int>> {
        if (books.isEmpty()) return emptyList()
        return books
            .groupBy { it.series.trim().ifEmpty { NO_SERIES_LABEL } }
            .entries
            .map { it.key to it.value.size }
            .sortedWith(
                compareBy<Pair<String, Int>> { it.first == NO_SERIES_LABEL }
                    .thenBy { it.first.lowercase() },
            )
    }

    fun extractTagCounts(books: List<BookEntity>): List<Pair<String, Int>> {
        if (books.isEmpty()) return emptyList()
        val displayNames = LinkedHashMap<String, String>()
        val counts = HashMap<String, Int>()
        books.forEach { book ->
            parseBookTags(book).forEach { tag ->
                val key = tag.lowercase()
                displayNames.putIfAbsent(key, tag)
                counts[key] = (counts[key] ?: 0) + 1
            }
        }
        return counts.entries
            .map { (key, count) -> (displayNames[key] ?: key) to count }
            .sortedWith(compareByDescending<Pair<String, Int>> { it.second }.thenBy { it.first.lowercase() })
    }

    fun extractTagFacets(
        allBooks: List<BookEntity>,
        filteredBooks: List<BookEntity>,
        includedTags: Set<String>,
        excludedTags: Set<String>,
        tagMatchAll: Boolean,
        hasOtherFilters: Boolean = false,
    ): List<TagFacetOption> {
        if (allBooks.isEmpty()) return emptyList()
        val displayNames = LinkedHashMap<String, String>()
        val totalCounts = HashMap<String, Int>()
        allBooks.forEach { book ->
            parseBookTags(book).forEach { tag ->
                val key = tag.lowercase()
                displayNames.putIfAbsent(key, tag)
                totalCounts[key] = (totalCounts[key] ?: 0) + 1
            }
        }
        val activeCounts = HashMap<String, Int>()
        filteredBooks.forEach { book ->
            parseBookTags(book).forEach { tag ->
                val key = tag.lowercase()
                activeCounts[key] = (activeCounts[key] ?: 0) + 1
            }
        }

        val incKeys = includedTags.map { it.trim().lowercase() }.filter { it.isNotEmpty() }.toSet()
        val excKeys = excludedTags.map { it.trim().lowercase() }.filter { it.isNotEmpty() }.toSet()
        val hasAnyFilter = incKeys.isNotEmpty() || excKeys.isNotEmpty() || hasOtherFilters

        return totalCounts.entries
            .map { (key, total) ->
                val matched = activeCounts[key] ?: 0
                val isInc = key in incKeys
                val isExc = key in excKeys
                val isAvailable = !hasAnyFilter || isInc || isExc || !tagMatchAll || matched > 0
                TagFacetOption(
                    tag = displayNames[key] ?: key,
                    totalCount = total,
                    matchedCount = matched,
                    isAvailable = isAvailable,
                )
            }
            .sortedWith(
                compareByDescending<TagFacetOption> {
                    val k = it.tag.lowercase()
                    if (k in incKeys || k in excKeys) 1 else 0
                }
                    .thenByDescending { if (it.isAvailable) 1 else 0 }
                    .thenByDescending { if (hasAnyFilter && tagMatchAll) it.matchedCount else it.totalCount }
                    .thenBy { it.tag.lowercase() },
            )
    }

    fun groupBooks(books: List<BookEntity>, mode: LibraryGroupMode): List<BookGroup> {
        if (books.isEmpty()) return emptyList()
        return when (mode) {
            LibraryGroupMode.ALL -> {
                val sorted = books.sortedBy { it.title.lowercase() }
                listOf(BookGroup(title = "Вся библиотека", books = sorted))
            }
            LibraryGroupMode.BY_AUTHOR -> {
                books
                    .groupBy { it.author.trim().ifEmpty { UNKNOWN_AUTHOR_LABEL } }
                    .entries
                    .sortedBy { it.key.lowercase() }
                    .map { (author, items) ->
                        val (inSeries, standalone) = items.partition { it.series.isNotBlank() }
                        val seriesSubGroups = inSeries
                            .groupBy { it.series.trim() }
                            .entries
                            .sortedBy { it.key.lowercase() }
                            .map { (seriesName, seriesItems) ->
                                BookSubGroup(
                                    title = seriesName,
                                    books = sortSeriesBooks(seriesItems),
                                )
                            }
                        val subGroups = when {
                            seriesSubGroups.isEmpty() -> listOf(
                                BookSubGroup(title = null, books = standalone.sortedBy { it.title.lowercase() }),
                            )
                            standalone.isEmpty() -> seriesSubGroups
                            else -> seriesSubGroups + BookSubGroup(
                                title = NO_SERIES_LABEL,
                                books = standalone.sortedBy { it.title.lowercase() },
                            )
                        }
                        val flattened = subGroups.flatMap { it.books }
                        BookGroup(
                            title = author,
                            books = flattened,
                            subGroups = subGroups,
                        )
                    }
            }
            LibraryGroupMode.BY_SERIES -> {
                val (inSeries, standalone) = books.partition { it.series.isNotBlank() }
                val seriesGroups = inSeries
                    .groupBy { it.series.trim() }
                    .entries
                    .sortedBy { it.key.lowercase() }
                    .map { (series, items) ->
                        val sorted = sortSeriesBooks(items)
                        BookGroup(title = series, books = sorted)
                    }
                if (standalone.isEmpty()) {
                    seriesGroups
                } else {
                    val sortedStandalone = standalone.sortedBy { it.title.lowercase() }
                    seriesGroups + BookGroup(title = NO_SERIES_LABEL, books = sortedStandalone)
                }
            }
        }
    }

    private fun sortSeriesBooks(items: List<BookEntity>): List<BookEntity> =
        items.sortedWith(
            compareBy<BookEntity> {
                if (it.seriesIndex > 0) it.seriesIndex else Int.MAX_VALUE
            }.thenBy { it.title.lowercase() },
        )

    fun pickContinueBook(books: List<BookEntity>): BookEntity? {
        if (books.isEmpty()) return null
        val withProgress = books.filter {
            it.progressPercent > 0.0 || it.chapterIdx > 0 || it.charOffset > 0
        }
        val syncedWinner = withProgress
            .filter { it.syncTimestampMs > 0L }
            .maxWithOrNull(compareBy<BookEntity> { it.syncTimestampMs }.thenBy { it.lastOpenedAt })
        if (syncedWinner != null) return syncedWinner

        return withProgress
            .filter { it.lastOpenedAt > 0L }
            .maxByOrNull { it.lastOpenedAt }
            ?: books.filter { it.lastOpenedAt > 0L }.maxByOrNull { it.lastOpenedAt }
    }

    fun isValidHexColor(input: String): Boolean = normalizeHexColor(input) != null

    fun normalizeHexColor(input: String): String? {
        val trimmed = input.trim()
        val withHash = if (trimmed.startsWith("#")) trimmed else "#$trimmed"
        val match = hexRegex.matchEntire(withHash) ?: return null
        return "#${match.groupValues[1].uppercase()}"
    }
}
