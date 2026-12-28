package com.myreader.app.sync

import com.myreader.app.data.db.BookEntity
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File
import java.util.Locale

class BookMatcherGoldenTest {

    private fun loadFixtureFile(relativePath: String): File =
        listOf(
            File(relativePath),
            File("../$relativePath"),
            File("../../$relativePath"),
        ).firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")

    @Test
    fun `BookMatcher matches Go golden fixture`() {
        val root = Json.parseToJsonElement(loadFixtureFile("testdata/golden/book_matcher.json").readText()).jsonObject

        for (scEl in root.getValue("scenarios").jsonArray) {
            val sc = scEl.jsonObject
            val name = sc.getValue("name").jsonPrimitive.content

            val localBooks = sc.getValue("localBooks").jsonArray.map { bEl ->
                val b = bEl.jsonObject
                BookEntity(
                    id = b.getValue("id").jsonPrimitive.long,
                    title = b.getValue("title").jsonPrimitive.content,
                    author = b.getValue("author").jsonPrimitive.content,
                    format = "fb2",
                    filePath = b.getValue("filePath").jsonPrimitive.content,
                    fileMd5 = b.getValue("fileMd5").jsonPrimitive.content,
                    driveFileId = b.getValue("driveFileId").jsonPrimitive.content,
                    filename = b.getValue("filename").jsonPrimitive.content,
                    addedAt = 0L,
                )
            }

            val remoteFiles = sc.getValue("remoteFiles").jsonArray.map { rEl ->
                val r = rEl.jsonObject
                DriveFile(
                    id = r.getValue("id").jsonPrimitive.content,
                    name = r.getValue("name").jsonPrimitive.content,
                    md5Checksum = r.getValue("md5Checksum").jsonPrimitive.content,
                    isFolder = r.getValue("isFolder").jsonPrimitive.boolean,
                    trashed = r.getValue("trashed").jsonPrimitive.boolean,
                )
            }

            val expected = sc.getValue("expected").jsonArray
            val got = BookMatcher.reconcileBooks(localBooks, remoteFiles)
            assertEquals("$name match count", expected.size, got.size)

            expected.forEachIndexed { idx, wantEl ->
                val want = wantEl.jsonObject
                val m = got[idx]
                assertEquals("$name[$idx] localBookId", want.getValue("localBookId").jsonPrimitive.long, m.localBookId)
                assertEquals(
                    "$name[$idx] remoteFileId",
                    want.getValue("remoteFileId").jsonPrimitive.content,
                    m.remoteFile?.id.orEmpty(),
                )
                assertEquals(
                    "$name[$idx] matchedBy",
                    want.getValue("matchedBy").jsonPrimitive.content,
                    m.matchedBy.name.lowercase(Locale.ROOT),
                )
                assertEquals("$name[$idx] needsLink", want.getValue("needsLink").jsonPrimitive.boolean, m.needsLink)
                assertEquals(
                    "$name[$idx] contentChanged",
                    want.getValue("contentChanged").jsonPrimitive.boolean,
                    m.contentChanged,
                )
            }
        }
    }
}
