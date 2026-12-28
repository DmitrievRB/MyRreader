package com.myreader.app.sync

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.charset.StandardCharsets

class MoonPoCodecTest {

    @Test
    fun parseAndFormatRealMoonSample() {
        val sample = "1789829259906*8@0#15099:42.7%".toByteArray(StandardCharsets.UTF_8)
        val parsed = MoonPoCodec.parsePo(sample)
        assertEquals(1789829259906L, parsed.timestampMs)
        assertEquals(8, parsed.chapter)
        assertEquals(0, parsed.splitIndex)
        assertEquals(15099, parsed.charOffset)
        assertEquals(42.7, parsed.percent, 0.001)

        val formatted = MoonPoCodec.formatPo(parsed)
        assertArrayEquals(sample, formatted)
    }

    @Test
    fun parseEdgeCasesAndRejectsInvalid() {
        val bomBytes = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte()) +
            " 1789829259906*0@1#250:12,5%\r\n".toByteArray(StandardCharsets.UTF_8)
        val parsed = MoonPoCodec.parsePo(bomBytes)
        assertEquals(0, parsed.chapter)
        assertEquals(1, parsed.splitIndex)
        assertEquals(250, parsed.charOffset)
        assertEquals(12.5, parsed.percent, 0.001)

        listOf("", "invalid", "123*1@0", "-1*1@0#10:5%", "123*1@0#10:abc%").forEach { bad ->
            val failed = runCatching { MoonPoCodec.parsePo(bad.toByteArray()) }.isFailure
            assertTrue("Expected failure for '$bad'", failed)
        }
    }

    @Test
    fun poFilenamesConversion() {
        assertEquals(
            "09 Закон джунлей. Книга 9.fb2.zip.po",
            MoonPoCodec.poFilenameForBook("09 Закон джунлей. Книга 9.fb2.zip"),
        )
        assertEquals(
            "09 Закон джунлей. Книга 9.fb2.zip",
            MoonPoCodec.bookFilenameFromPo("09 Закон джунлей. Книга 9.fb2.zip.po"),
        )
        assertEquals("", MoonPoCodec.bookFilenameFromPo("notes.txt"))
    }

    @Test
    fun resolvePoPositionUsesChapterOrPercentFallback() {
        val chapters = listOf(
            MoonPoCodec.ChapterSummary(index = 0, startChar = 0, charLength = 1000),
            MoonPoCodec.ChapterSummary(index = 1, startChar = 1000, charLength = 1000),
            MoonPoCodec.ChapterSummary(index = 2, startChar = 2000, charLength = 1000),
            MoonPoCodec.ChapterSummary(index = 3, startChar = 3000, charLength = 1000),
        )
        val total = 4000

        // 1. Within 3% tolerance -> trusts chapter_idx + char_offset
        val r1 = MoonPoCodec.resolvePoPosition(
            MoonPoCodec.PoPosition(timestampMs = 1L, chapter = 1, charOffset = 500, percent = 38.0),
            chapters,
            total,
        )
        assertFalse(r1.usedPercentFallback)
        assertEquals(1, r1.chapterIdx)
        assertEquals(500, r1.charOffset)

        // 2. Divergence > 3% -> fallback to percent (65% of 4000 = 2600 -> chapter 2, offset 600)
        val r2 = MoonPoCodec.resolvePoPosition(
            MoonPoCodec.PoPosition(timestampMs = 1L, chapter = 0, charOffset = 100, percent = 65.0),
            chapters,
            total,
        )
        assertTrue(r2.usedPercentFallback)
        assertEquals(2, r2.chapterIdx)
        assertEquals(600, r2.charOffset)
        assertEquals(65.0, r2.progressPercent, 0.001)

        // 3. Out-of-range chapter -> fallback to percent
        val r3 = MoonPoCodec.resolvePoPosition(
            MoonPoCodec.PoPosition(timestampMs = 1L, chapter = 99, charOffset = 10, percent = 80.0),
            chapters,
            total,
        )
        assertTrue(r3.usedPercentFallback)
        assertEquals(3, r3.chapterIdx)
        assertEquals(200, r3.charOffset)
    }
}
