package com.myreader.app.reader

import com.myreader.app.data.db.VocabWordEntity
import com.myreader.app.data.model.LanguageConstants
import com.myreader.app.data.model.LayerEntry
import com.myreader.app.data.model.LayerFile
import com.myreader.app.data.model.WordCheckItem
import com.myreader.app.data.model.normalizeVocabLemma
import java.util.Locale

private val WORD_CHECK_BLANK_REGEX = Regex("""_{2,}|\[\.\.\.\]|\.{3,}|…""")

fun normalizeCheckWindowSize(raw: Int): Int = when {
    raw < 1 -> LanguageConstants.DEFAULT_CHECK_WINDOW_CHAPTERS
    raw > 3 -> 3
    else -> raw
}

/**
 * Tracks forward chapter transitions within a reading window (1–3 chapters) and decides when
 * to offer an optional word check of 3–5 silent words.
 * Mirrors `frontend/src/reader/wordCheckLogic.js`.
 */
class WordCheckWindowTracker(
    windowChapters: Int = LanguageConstants.DEFAULT_CHECK_WINDOW_CHAPTERS,
) {
    private var windowSize: Int = normalizeCheckWindowSize(windowChapters)
    private val visitedChapters = linkedSetOf<Int>()
    private val completedWindows = hashSetOf<String>()
    private val checkedChapters = hashSetOf<Int>()
    var inFlight: Boolean = false

    fun setWindowChapters(windowChapters: Int) {
        windowSize = normalizeCheckWindowSize(windowChapters)
        trimToWindowSize()
    }

    fun recordChapterTransition(prevChapterIdx: Int, nextChapterIdx: Int): List<Int>? {
        if (inFlight) return null
        if (prevChapterIdx < 0 || nextChapterIdx <= prevChapterIdx) return null
        if (prevChapterIdx in checkedChapters) return null
        visitedChapters.add(prevChapterIdx)
        if (visitedChapters.size < windowSize) return null
        val sorted = visitedChapters.sorted()
        val key = sorted.joinToString(",")
        if (key in completedWindows) return null
        return sorted
    }

    fun markWindowShown(chapters: Collection<Int>) {
        val sorted = chapters.filter { it >= 0 }.distinct().sorted()
        if (sorted.isNotEmpty()) {
            completedWindows.add(sorted.joinToString(","))
            checkedChapters.addAll(sorted)
        }
        visitedChapters.clear()
    }

    fun trimToWindowSize() {
        if (visitedChapters.size <= windowSize) return
        val keep = visitedChapters.sorted().takeLast(windowSize)
        visitedChapters.clear()
        visitedChapters.addAll(keep)
    }

    fun reset() {
        visitedChapters.clear()
        completedWindows.clear()
        checkedChapters.clear()
        inFlight = false
    }
}

data class WordCheckSentences(
    val raw: String,
    val filled: String,
    val masked: String,
)

/**
 * Mirrors Go `buildWordCheckSentences` in `word_check.go`.
 * Always builds `masked` from the Russian `textAnchor`, ignoring English `checkPrompt.sentence`.
 */
fun buildWordCheckSentences(entry: LayerEntry): WordCheckSentences {
    val target = entry.targetText.trim().ifEmpty { entry.lemma.trim() }
    val masked = buildMaskedAnchorSentence(entry)
    val rawSentence = entry.checkPrompt.sentence.trim()
    if (rawSentence.isNotEmpty()) {
        val blankMatch = WORD_CHECK_BLANK_REGEX.find(rawSentence)
        if (blankMatch != null) {
            val filled = rawSentence.replaceRange(blankMatch.range, target)
            return WordCheckSentences(rawSentence, filled, masked)
        }
        return WordCheckSentences(rawSentence, rawSentence, masked)
    }
    return WordCheckSentences("", buildFilledAnchorSentence(entry, target), masked)
}

private fun joinMaskedAnchor(left: String, right: String): String {
    val sb = StringBuilder()
    if (left.isNotEmpty()) {
        sb.append(left)
        if (left.last() !in "«([\"„") {
            sb.append(' ')
        }
    }
    sb.append("...")
    if (right.isNotEmpty()) {
        if (right.first() !in ",.!?;:»)]…\"“") {
            sb.append(' ')
        }
        sb.append(right)
    }
    return sb.toString().trim()
}

private fun findSubsliceFold(haystack: String, needle: String): IntRange? {
    if (needle.isEmpty() || needle.length > haystack.length) return null
    for (i in 0..(haystack.length - needle.length)) {
        if (haystack.regionMatches(i, needle, 0, needle.length, ignoreCase = true)) {
            return i until (i + needle.length)
        }
    }
    return null
}

private fun buildMaskedAnchorSentence(entry: LayerEntry): String {
    val rawPrefix = entry.textAnchor.prefix
    val rawAnchor = entry.textAnchor.anchor
    val rawSuffix = entry.textAnchor.suffix
    val source = entry.sourceText.trim()

    if (rawAnchor.isNotBlank() && source.isNotEmpty()) {
        val range = findSubsliceFold(rawAnchor, source)
        if (range != null) {
            val left = (rawPrefix + rawAnchor.substring(0, range.first)).trim()
            val right = (rawAnchor.substring(range.last + 1) + rawSuffix).trim()
            if (left.isNotEmpty() || right.isNotEmpty()) {
                return joinMaskedAnchor(left, right)
            }
        }
    }
    val left = rawPrefix.trim()
    val right = rawSuffix.trim()
    if (left.isNotEmpty() || right.isNotEmpty()) {
        return joinMaskedAnchor(left, right)
    }
    return "..."
}

private fun buildFilledAnchorSentence(entry: LayerEntry, target: String): String {
    val rawPrefix = entry.textAnchor.prefix
    val rawAnchor = entry.textAnchor.anchor
    val rawSuffix = entry.textAnchor.suffix
    val source = entry.sourceText.trim()

    if (rawAnchor.isNotBlank() && source.isNotEmpty()) {
        val range = findSubsliceFold(rawAnchor, source)
        if (range != null) {
            val left = (rawPrefix + rawAnchor.substring(0, range.first)).trim()
            val right = (rawAnchor.substring(range.last + 1) + rawSuffix).trim()
            if (left.isNotEmpty() || right.isNotEmpty()) {
                return listOf(left, target, right).filter { it.isNotEmpty() }.joinToString(" ").trim()
            }
        }
    }
    val left = rawPrefix.trim()
    val right = rawSuffix.trim()
    if (left.isNotEmpty() || right.isNotEmpty()) {
        return listOf(left, target, right).filter { it.isNotEmpty() }.joinToString(" ").trim()
    }
    return target
}

/**
 * Deterministic xorshift32 shuffle keyed by FNV-1a 32-bit hash, mirroring Go `deterministicShuffle`.
 */
fun deterministicShuffle(items: List<String>, seed: String): List<String> {
    val out = items.toMutableList()
    if (out.size <= 1) return out
    var hash = 0x811c9dc5u
    for (byte in seed.toByteArray(Charsets.UTF_8)) {
        hash = hash xor (byte.toInt() and 0xFF).toUInt()
        hash *= 0x01000193u
    }
    var state = if (hash == 0u) 0x9e3779b9u else hash
    for (i in out.lastIndex downTo 1) {
        state = state xor (state shl 13)
        state = state xor (state shr 17)
        state = state xor (state shl 5)
        val j = (state % (i + 1).toUInt()).toInt()
        val tmp = out[i]
        out[i] = out[j]
        out[j] = tmp
    }
    return out
}

private fun englishInflectionStem(word: String): String {
    val w = word.trim().lowercase(Locale.ROOT)
    if (w.isEmpty() || w.any { it == ' ' || it == '\t' || it == '-' }) return w
    if (w.length < 4) return w
    if (w.any { it !in 'a'..'z' }) return w
    return when {
        w.length > 4 && w.endsWith("ies") -> w.dropLast(3) + "y"
        w.length > 5 && w.endsWith("ied") -> w.dropLast(3) + "y"
        w.length > 5 && (
            w.endsWith("shes") || w.endsWith("ches") ||
                w.endsWith("xes") || w.endsWith("zes") || w.endsWith("sses")
            ) -> w.dropLast(2)
        w.length >= 6 && w.endsWith("ing") -> w.dropLast(3)
        w.length >= 5 && w.endsWith("ed") -> w.dropLast(2)
        w.endsWith("s") && !w.endsWith("ss") && !w.endsWith("us") && !w.endsWith("is") -> w.dropLast(1)
        else -> w
    }
}

private fun isSimpleInflectionPair(shorter: String, longer: String): Boolean {
    if (!longer.startsWith(shorter)) return false
    return when (longer.substring(shorter.length)) {
        "s", "es", "d", "ed", "ing", "e" -> true
        else -> false
    }
}

internal fun isSameWordFamily(a: String, b: String): Boolean {
    val na = a.trim().lowercase(Locale.ROOT)
    val nb = b.trim().lowercase(Locale.ROOT)
    if (na.isEmpty() || nb.isEmpty()) return false
    if (na == nb) return true
    if (englishInflectionStem(na) == englishInflectionStem(nb)) return true
    return when {
        na.length < nb.length -> isSimpleInflectionPair(na, nb)
        nb.length < na.length -> isSimpleInflectionPair(nb, na)
        else -> false
    }
}

fun collectDistractors(
    correct: String,
    primary: List<String>,
    fallback: List<String>,
    maxDistractors: Int = 3,
    extraExcluded: List<String> = emptyList(),
): List<String> {
    val excluded = ArrayList<String>(1 + extraExcluded.size + maxDistractors)
    if (correct.isNotBlank()) excluded.add(correct.trim())
    for (ex in extraExcluded) {
        if (ex.isNotBlank()) excluded.add(ex.trim())
    }
    val out = ArrayList<String>(maxDistractors)
    fun addFrom(list: List<String>) {
        for (raw in list) {
            if (out.size >= maxDistractors) return
            val valStr = raw.trim()
            if (valStr.isEmpty()) continue
            if (excluded.any { isSameWordFamily(it, valStr) }) continue
            excluded.add(valStr)
            out.add(valStr)
        }
    }
    addFrom(primary)
    addFrom(fallback)
    return out
}

data class WindowLayerCandidates(
    val entryIds: List<String>,
    val lemmas: List<String>,
    val entryByLemma: Map<String, LayerEntry>,
    val targetPool: List<String>,
    val meaningPool: List<String>,
)

private fun preferEntryForCheck(candidate: LayerEntry, current: LayerEntry): Boolean {
    val cHasAnchor = candidate.textAnchor.prefix.isNotBlank() || candidate.textAnchor.suffix.isNotBlank()
    val curHasAnchor = current.textAnchor.prefix.isNotBlank() || current.textAnchor.suffix.isNotBlank()
    if (cHasAnchor != curHasAnchor) return cHasAnchor
    if (candidate.checkPrompt.distractors.size != current.checkPrompt.distractors.size) {
        return candidate.checkPrompt.distractors.size > current.checkPrompt.distractors.size
    }
    return candidate.priority > current.priority
}

fun collectWindowLayerCandidates(layer: LayerFile, chapters: List<Int>): WindowLayerCandidates {
    val chSet = chapters.toSet()
    val entryIds = ArrayList<String>()
    val lemmas = ArrayList<String>()
    val entryByLemma = LinkedHashMap<String, LayerEntry>()
    val windowTargets = ArrayList<String>()
    val otherTargets = ArrayList<String>()
    val windowMeanings = ArrayList<String>()
    val otherMeanings = ArrayList<String>()

    for (entry in layer.entries) {
        if (entry.stage > LanguageConstants.LANGUAGE_MVP_MAX_STAGE) continue
        val inWindow = entry.chapterIdx in chSet
        val targetKey = normalizeVocabLemma(entry.lemma).ifEmpty { entry.targetText.trim().lowercase(Locale.ROOT) }
        if (targetKey.isNotEmpty()) {
            if (inWindow) windowTargets.add(targetKey) else otherTargets.add(targetKey)
        }
        val ru = entry.gloss.ru.trim()
        if (ru.isNotEmpty()) {
            if (inWindow) windowMeanings.add(ru) else otherMeanings.add(ru)
        }
        if (!inWindow) continue
        val id = entry.entryId.trim()
        if (id.isNotEmpty()) entryIds.add(id)
        val lemma = normalizeVocabLemma(entry.lemma).ifEmpty { normalizeVocabLemma(entry.targetText) }
        if (lemma.isEmpty()) continue
        val existing = entryByLemma[lemma]
        if (existing == null) {
            lemmas.add(lemma)
            entryByLemma[lemma] = entry
        } else if (preferEntryForCheck(entry, existing)) {
            entryByLemma[lemma] = entry
        }
    }
    return WindowLayerCandidates(
        entryIds = entryIds,
        lemmas = lemmas,
        entryByLemma = entryByLemma,
        targetPool = windowTargets + otherTargets,
        meaningPool = windowMeanings + otherMeanings,
    )
}

fun buildWordCheckItems(
    selected: List<VocabWordEntity>,
    entryByLemma: Map<String, LayerEntry>,
    targetPool: List<String>,
    meaningPool: List<String>,
    bookFileHash: String,
    bookFileMd5: String,
): List<WordCheckItem> {
    val items = ArrayList<WordCheckItem>(selected.size)
    for (w in selected) {
        val normLemma = normalizeVocabLemma(w.lemma)
        val entry = entryByLemma[normLemma] ?: continue
        val correctWord = normalizeVocabLemma(entry.lemma)
            .ifEmpty { normalizeVocabLemma(w.lemma) }
            .ifEmpty { entry.targetText.trim() }
        val correctMeaning = entry.gloss.ru.trim()
        val sentences = buildWordCheckSentences(entry)
        val seed = "${entry.entryId}:${w.lemma}"

        val distractors = collectDistractors(
            correct = correctWord,
            primary = entry.checkPrompt.distractors,
            fallback = targetPool,
            maxDistractors = 3,
            extraExcluded = listOf(entry.targetText),
        )
        val wordOptions = deterministicShuffle(listOf(correctWord) + distractors, "$seed:en")

        val meaningOptions = if (correctMeaning.isNotEmpty()) {
            val ruDistractors = collectDistractors(correctMeaning, emptyList(), meaningPool, 3)
            if (ruDistractors.isNotEmpty()) {
                deterministicShuffle(listOf(correctMeaning) + ruDistractors, "$seed:ru")
            } else {
                emptyList()
            }
        } else {
            emptyList()
        }

        items.add(
            WordCheckItem(
                entryId = entry.entryId,
                lemma = w.lemma,
                entityUuid = w.entityUuid,
                displayText = correctWord,
                targetText = correctWord,
                sourceText = entry.sourceText.trim(),
                bookFileHash = bookFileHash,
                bookFileMd5 = bookFileMd5,
                ru = correctMeaning,
                hint = entry.gloss.hint.trim(),
                ipa = entry.gloss.ipa.trim(),
                sentence = sentences.raw,
                filledSentence = sentences.filled,
                maskedSentence = sentences.masked,
                distractors = distractors,
                wordOptions = wordOptions,
                meaningOptions = meaningOptions,
                correctWord = correctWord,
                correctMeaning = correctMeaning,
            )
        )
    }
    return items
}
