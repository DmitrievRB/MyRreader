package com.myreader.app.sync

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.Locale

class MoonPoCodecGoldenTest {

    private fun loadFixtureFile(relativePath: String): File =
        listOf(
            File(relativePath),
            File("../$relativePath"),
            File("../../$relativePath"),
        ).firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")

    @Test
    fun `MoonPoCodec matches Go golden fixture`() {
        val root = Json.parseToJsonElement(loadFixtureFile("testdata/golden/po_codec.json").readText()).jsonObject
        val eps = 1e-6

        // parseCases
        for (el in root.getValue("parseCases").jsonArray) {
            val tc = el.jsonObject
            val name = tc.getValue("name").jsonPrimitive.content
            val input = tc.getValue("input").jsonPrimitive.content
            val bom = tc.getValue("bom").jsonPrimitive.boolean
            val wantError = tc.getValue("wantError").jsonPrimitive.boolean
            val rawBytes = input.toByteArray(StandardCharsets.UTF_8)
            val bytes = if (bom) byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte()) + rawBytes else rawBytes

            if (wantError) {
                try {
                    val parsed = MoonPoCodec.parsePo(bytes)
                    fail("parse/$name: expected error for \"$input\", got $parsed")
                } catch (_: IllegalArgumentException) {
                    // expected
                }
                continue
            }

            val want = tc.getValue("want").jsonObject
            val got = MoonPoCodec.parsePo(bytes)
            assertEquals("parse/$name timestampMs", want.getValue("timestampMs").jsonPrimitive.long, got.timestampMs)
            assertEquals("parse/$name chapter", want.getValue("chapter").jsonPrimitive.int, got.chapter)
            assertEquals("parse/$name splitIndex", want.getValue("splitIndex").jsonPrimitive.int, got.splitIndex)
            assertEquals("parse/$name charOffset", want.getValue("charOffset").jsonPrimitive.int, got.charOffset)
            assertEquals("parse/$name percent", want.getValue("percent").jsonPrimitive.double, got.percent, eps)
        }

        // formatCases
        for (el in root.getValue("formatCases").jsonArray) {
            val tc = el.jsonObject
            val name = tc.getValue("name").jsonPrimitive.content
            val p = tc.getValue("pos").jsonObject
            val pos = MoonPoCodec.PoPosition(
                timestampMs = p.getValue("timestampMs").jsonPrimitive.long,
                chapter = p.getValue("chapter").jsonPrimitive.int,
                splitIndex = p.getValue("splitIndex").jsonPrimitive.int,
                charOffset = p.getValue("charOffset").jsonPrimitive.int,
                percent = p.getValue("percent").jsonPrimitive.double,
            )
            val got = String(MoonPoCodec.formatPo(pos), StandardCharsets.UTF_8)
            assertEquals("format/$name", tc.getValue("want").jsonPrimitive.content, got)
        }

        // resolveCases
        for (el in root.getValue("resolveCases").jsonArray) {
            val tc = el.jsonObject
            val name = tc.getValue("name").jsonPrimitive.content
            val p = tc.getValue("po").jsonObject
            val po = MoonPoCodec.PoPosition(
                timestampMs = p.getValue("timestampMs").jsonPrimitive.long,
                chapter = p.getValue("chapter").jsonPrimitive.int,
                splitIndex = p.getValue("splitIndex").jsonPrimitive.int,
                charOffset = p.getValue("charOffset").jsonPrimitive.int,
                percent = p.getValue("percent").jsonPrimitive.double,
            )
            val chapters = tc.getValue("chapters").jsonArray.map { chEl ->
                val ch = chEl.jsonObject
                MoonPoCodec.ChapterSummary(
                    index = ch.getValue("index").jsonPrimitive.int,
                    startChar = ch.getValue("startChar").jsonPrimitive.int,
                    charLength = ch.getValue("charLength").jsonPrimitive.int,
                )
            }
            val totalChars = tc.getValue("totalChars").jsonPrimitive.int
            val want = tc.getValue("want").jsonObject
            val got = MoonPoCodec.resolvePoPosition(po, chapters, totalChars)
            assertEquals("resolve/$name chapterIdx", want.getValue("chapterIdx").jsonPrimitive.int, got.chapterIdx)
            assertEquals("resolve/$name charOffset", want.getValue("charOffset").jsonPrimitive.int, got.charOffset)
            assertEquals(
                "resolve/$name usedPercentFallback",
                want.getValue("usedPercentFallback").jsonPrimitive.boolean,
                got.usedPercentFallback,
            )
            assertEquals(
                "resolve/$name progressPercent",
                want.getValue("progressPercent").jsonPrimitive.double,
                got.progressPercent,
                eps,
            )
            assertEquals(
                "resolve/$name divergencePercent",
                want.getValue("divergencePercent").jsonPrimitive.double,
                got.divergencePercent,
                eps,
            )
        }

        // filenameCases
        for (el in root.getValue("filenameCases").jsonArray) {
            val tc = el.jsonObject
            val input = tc.getValue("input").jsonPrimitive.content
            assertEquals(
                "poFilenameForBook($input)",
                tc.getValue("poFilename").jsonPrimitive.content,
                MoonPoCodec.poFilenameForBook(input),
            )
            assertEquals(
                "bookFilenameFromPo($input)",
                tc.getValue("bookFromPo").jsonPrimitive.content,
                MoonPoCodec.bookFilenameFromPo(input),
            )
            assertEquals(
                "isMoonPoFile($input)",
                tc.getValue("isMoonPo").jsonPrimitive.boolean,
                MoonPoCodec.isMoonPoFile(input),
            )
        }

        assertTrue(root.getValue("resolveCases").jsonArray.isNotEmpty())
        assertTrue(Locale.US.language == "en")
    }
}
