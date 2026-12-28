package com.myreader.app.sync

import com.myreader.app.parser.ParsedChapter
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt

/**
 * Parses, formats, and resolves Moon+ Reader `.po` position files:
 * `<timestamp_ms>*<chapter>@<split>#<char_offset>:<percent>%`
 * Example: `1789829259906*8@0#15099:42.7%`
 *
 * Parity with Go `internal/sync/po.go` and ADR-003.
 */
object MoonPoCodec {
    const val PERCENT_DIVERGENCE_THRESHOLD = 3.0

    data class PoPosition(
        val timestampMs: Long,
        val chapter: Int,
        val splitIndex: Int = 0,
        val charOffset: Int,
        val percent: Double,
        val raw: String = "",
    )

    data class ChapterSummary(
        val index: Int,
        val startChar: Int,
        val charLength: Int,
    )

    data class ResolvedPosition(
        val chapterIdx: Int,
        val charOffset: Int,
        val progressPercent: Double,
        val usedPercentFallback: Boolean = false,
        val divergencePercent: Double = 0.0,
    )

    fun parsePo(data: ByteArray): PoPosition {
        var start = 0
        if (data.size >= 3 &&
            data[0] == 0xEF.toByte() &&
            data[1] == 0xBB.toByte() &&
            data[2] == 0xBF.toByte()
        ) {
            start = 3
        }
        val raw = String(data, start, data.size - start, StandardCharsets.UTF_8).trim()
        if (raw.isEmpty()) {
            throw IllegalArgumentException("Пустой .po файл")
        }

        val starIdx = raw.indexOf('*')
        val atIdx = raw.indexOf('@')
        val hashIdx = raw.indexOf('#')
        val colonIdx = raw.indexOf(':')
        if (starIdx <= 0 || atIdx <= starIdx + 1 || hashIdx <= atIdx + 1 || colonIdx <= hashIdx + 1) {
            throw IllegalArgumentException("Некорректный формат .po: \"$raw\"")
        }

        val tsStr = raw.substring(0, starIdx).trim()
        val chapStr = raw.substring(starIdx + 1, atIdx).trim()
        val splitStr = raw.substring(atIdx + 1, hashIdx).trim()
        val offStr = raw.substring(hashIdx + 1, colonIdx).trim()
        var rest = raw.substring(colonIdx + 1).trim()
        val pctIdx = rest.indexOf('%')
        if (pctIdx >= 0) {
            rest = rest.substring(0, pctIdx)
        }
        rest = rest.trim().replace(',', '.')

        val ts = tsStr.toLongOrNull()?.takeIf { it >= 0L }
            ?: throw IllegalArgumentException("Некорректный timestamp в .po: \"$tsStr\"")
        val chap = chapStr.toIntOrNull()?.takeIf { it >= 0 }
            ?: throw IllegalArgumentException("Некорректный chapter в .po: \"$chapStr\"")
        val splitIdx = splitStr.toIntOrNull()?.takeIf { it >= 0 }
            ?: throw IllegalArgumentException("Некорректный splitIndex в .po: \"$splitStr\"")
        val charOff = offStr.toIntOrNull()?.takeIf { it >= 0 }
            ?: throw IllegalArgumentException("Некорректный charOffset в .po: \"$offStr\"")
        val pctRaw = rest.toDoubleOrNull()?.takeIf { !it.isNaN() && !it.isInfinite() }
            ?: throw IllegalArgumentException("Некорректный процент в .po: \"$rest\"")

        return PoPosition(
            timestampMs = ts,
            chapter = chap,
            splitIndex = splitIdx,
            charOffset = charOff,
            percent = pctRaw.coerceIn(0.0, 100.0),
            raw = raw,
        )
    }

    fun formatPo(pos: PoPosition): ByteArray {
        val pct = pos.percent.coerceIn(0.0, 100.0)
        val chap = pos.chapter.coerceAtLeast(0)
        val split = pos.splitIndex.coerceAtLeast(0)
        val off = pos.charOffset.coerceAtLeast(0)
        val text = String.format(Locale.US, "%d*%d@%d#%d:%.1f%%", pos.timestampMs, chap, split, off, pct)
        return text.toByteArray(StandardCharsets.UTF_8)
    }

    fun poFilenameForBook(bookFilename: String): String {
        val base = File(bookFilename.trim()).name
        if (base.isEmpty() || base == ".") return ""
        return "$base.po"
    }

    fun bookFilenameFromPo(poName: String): String {
        val base = File(poName.trim()).name
        if (base.length <= 3 || !base.lowercase(Locale.ROOT).endsWith(".po")) return ""
        return base.dropLast(3)
    }

    fun isMoonPoFile(name: String): Boolean {
        val lower = name.trim().lowercase(Locale.ROOT)
        return lower.endsWith(".po") && lower.length > 3
    }

    fun toChapterSummaries(chapters: List<ParsedChapter>): List<ChapterSummary> =
        chapters.map { ChapterSummary(index = it.index, startChar = it.startChar, charLength = it.charLength) }

    fun resolvePoPosition(
        po: PoPosition,
        chapters: List<ChapterSummary>,
        totalChars: Int,
    ): ResolvedPosition {
        val pct = po.percent.coerceIn(0.0, 100.0)
        if (chapters.isEmpty()) {
            return ResolvedPosition(
                chapterIdx = po.chapter.coerceAtLeast(0),
                charOffset = po.charOffset.coerceAtLeast(0),
                progressPercent = pct,
            )
        }

        val effectiveTotal = if (totalChars > 0) {
            totalChars
        } else {
            val last = chapters.last()
            last.startChar + last.charLength
        }

        if (po.chapter in chapters.indices) {
            val ch = chapters[po.chapter]
            val localOff = po.charOffset.coerceIn(0, ch.charLength)
            if (effectiveTotal <= 0) {
                return ResolvedPosition(
                    chapterIdx = po.chapter,
                    charOffset = localOff,
                    progressPercent = pct,
                )
            }

            val candPct = (ch.startChar + localOff).toDouble() / effectiveTotal.toDouble() * 100.0
            val diff = abs(candPct - pct)
            if (diff <= PERCENT_DIVERGENCE_THRESHOLD) {
                val resolvedPct = if (pct <= 0.0 && candPct > 0.0) candPct else pct
                return ResolvedPosition(
                    chapterIdx = po.chapter,
                    charOffset = localOff,
                    progressPercent = resolvedPct,
                    usedPercentFallback = false,
                    divergencePercent = diff,
                )
            }

            return resolveByPercent(pct, chapters, effectiveTotal).copy(
                usedPercentFallback = true,
                divergencePercent = diff,
            )
        }

        return resolveByPercent(pct, chapters, effectiveTotal).copy(
            usedPercentFallback = true,
            divergencePercent = 100.0,
        )
    }

    private fun resolveByPercent(
        pct: Double,
        chapters: List<ChapterSummary>,
        totalChars: Int,
    ): ResolvedPosition {
        if (chapters.isEmpty()) return ResolvedPosition(0, 0, pct)
        if (totalChars <= 0) return ResolvedPosition(0, 0, pct)

        val targetGlobal = (pct.coerceIn(0.0, 100.0) / 100.0 * totalChars.toDouble())
            .roundToInt()
            .coerceIn(0, totalChars)

        for (ch in chapters) {
            val endChar = ch.startChar + ch.charLength
            if (targetGlobal <= endChar || ch.index == chapters.lastIndex) {
                val localOff = (targetGlobal - ch.startChar).coerceIn(0, ch.charLength)
                return ResolvedPosition(
                    chapterIdx = ch.index,
                    charOffset = localOff,
                    progressPercent = pct,
                )
            }
        }

        val last = chapters.last()
        return ResolvedPosition(
            chapterIdx = last.index,
            charOffset = last.charLength,
            progressPercent = pct,
        )
    }
}
