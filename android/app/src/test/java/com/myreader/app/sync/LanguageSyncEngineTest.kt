package com.myreader.app.sync

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.RecordVocabEventInput
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.VocabStatus
import com.myreader.app.data.model.VocabSyncPacket
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.sync.transport.GoogleDriveTransport
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File
import java.nio.charset.StandardCharsets
import java.security.MessageDigest

private class LanguageFakeDriveApi : DriveApi {
    var statusState = DriveSyncStatus(
        hasCredentials = true,
        connected = true,
        booksFolderId = "books-root",
    )
    val folders = linkedMapOf<String, MutableList<DriveFile>>()
    val contents = linkedMapOf<String, ByteArray>()
    var failNextUpload = false
    var moveCalls = 0
    private var idSeq = 0

    override fun status(): DriveSyncStatus = statusState
    override suspend fun ensureValidToken(): String = "fake-token"

    override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> {
        val list = folders[folderId].orEmpty()
        return if (onlyFolders) list.filter { it.isFolder } else list.toList()
    }

    override suspend fun getFile(fileId: String): DriveFile =
        folders.values.flatten().firstOrNull { it.id == fileId } ?: DriveFile(id = fileId, name = "$fileId.json")

    override suspend fun browseFolder(folderId: String): FolderListing {
        val cur = DriveFile(id = folderId, name = folderId, isFolder = true)
        val children = listChildren(folderId)
        return FolderListing(cur, emptyList(), children.filter { it.isFolder }, children.filter { !it.isFolder })
    }

    override suspend fun createFolder(parentId: String, name: String): DriveFile {
        val existing = folders[parentId].orEmpty().firstOrNull { it.isFolder && it.name == name }
        if (existing != null) return existing
        val f = DriveFile(id = "fld-${++idSeq}-$name", name = name, isFolder = true, parents = listOf(parentId))
        folders.getOrPut(parentId) { mutableListOf() }.add(f)
        return f
    }

    override suspend fun discoverFolders(): DiscoveryResult = DiscoveryResult()

    override suspend fun downloadBytes(fileId: String, maxBytes: Long): ByteArray =
        contents[fileId]?.copyOf() ?: error("not found: $fileId")

    override suspend fun downloadFileToPath(fileId: String, destFile: File) {
        val data = contents[fileId] ?: error("not found: $fileId")
        destFile.parentFile?.mkdirs()
        destFile.writeBytes(data)
    }

    override suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray): DriveFile {
        if (failNextUpload) {
            failNextUpload = false
            error("network offline")
        }
        val id = "drv-${++idSeq}-$name"
        val df = DriveFile(
            id = id,
            name = name,
            size = bytes.size.toLong(),
            md5Checksum = md5Hex(bytes),
            parents = listOf(parentId),
        )
        contents[id] = bytes.copyOf()
        folders.getOrPut(parentId) { mutableListOf() }.add(df)
        return df
    }

    override suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String): DriveFile =
        uploadNewFile(parentId, remoteName, mimeType, localFile.readBytes())

    override suspend fun updateFileContent(fileId: String, newName: String?, mimeType: String, bytes: ByteArray): DriveFile {
        if (failNextUpload) {
            failNextUpload = false
            error("network offline")
        }
        contents[fileId] = bytes.copyOf()
        val updated = DriveFile(
            id = fileId,
            name = newName ?: getFile(fileId).name,
            size = bytes.size.toLong(),
            md5Checksum = md5Hex(bytes),
        )
        folders.values.forEach { list ->
            val idx = list.indexOfFirst { it.id == fileId }
            if (idx >= 0) {
                list[idx] = updated.copy(parents = list[idx].parents)
            }
        }
        return updated
    }

    override suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String?): DriveFile {
        moveCalls++
        var removed: DriveFile? = null
        if (removeParentId.isNotBlank()) {
            folders[removeParentId]?.let { list ->
                val idx = list.indexOfFirst { it.id == fileId }
                if (idx >= 0) removed = list.removeAt(idx)
            }
        }
        if (removed == null) {
            folders.values.forEach { list ->
                val idx = list.indexOfFirst { it.id == fileId }
                if (idx >= 0) removed = list.removeAt(idx)
            }
        }
        val base = removed ?: DriveFile(id = fileId, name = fileId)
        val moved = base.copy(
            name = newName?.takeIf { it.isNotBlank() } ?: base.name,
            parents = listOf(addParentId),
        )
        folders.getOrPut(addParentId) { mutableListOf() }.add(moved)
        return moved
    }

    override suspend fun deleteFile(fileId: String) {
        contents.remove(fileId)
        folders.values.forEach { it.removeAll { f -> f.id == fileId } }
    }

    fun putFile(folderId: String, id: String, name: String, bytes: ByteArray) {
        val df = DriveFile(id = id, name = name, size = bytes.size.toLong(), md5Checksum = md5Hex(bytes), parents = listOf(folderId))
        contents[id] = bytes.copyOf()
        folders.getOrPut(folderId) { mutableListOf() }.add(df)
    }

    fun putFolder(parentId: String, id: String, name: String) {
        folders.getOrPut(parentId) { mutableListOf() }.add(DriveFile(id = id, name = name, isFolder = true, parents = listOf(parentId)))
    }

    private fun md5Hex(bytes: ByteArray): String =
        MessageDigest.getInstance("MD5").digest(bytes).joinToString("") { "%02x".format(it) }
}

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class LanguageSyncEngineTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var dbA: MyReaderDatabase
    private lateinit var dbB: MyReaderDatabase
    private lateinit var libRepoA: LibraryRepository
    private lateinit var libRepoB: LibraryRepository
    private lateinit var langRepoA: LanguageRepository
    private lateinit var langRepoB: LanguageRepository
    private lateinit var storageA: AppStorage
    private lateinit var storageB: AppStorage
    private lateinit var drive: LanguageFakeDriveApi

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        dbA = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java).allowMainThreadQueries().build()
        dbB = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java).allowMainThreadQueries().build()
        libRepoA = LibraryRepository(dbA)
        libRepoB = LibraryRepository(dbB)
        langRepoA = LanguageRepository(dbA)
        langRepoB = LanguageRepository(dbB)
        storageA = AppStorage(tempFolder.newFolder("filesA"), tempFolder.newFolder("cacheA")).apply { ensureDirectories() }
        storageB = AppStorage(tempFolder.newFolder("filesB"), tempFolder.newFolder("cacheB")).apply { ensureDirectories() }
        drive = LanguageFakeDriveApi()
    }

    @After
    fun tearDown() {
        dbA.close()
        dbB.close()
    }

    private fun buildLayerJson(
        fileHash: String,
        fileMd5: String,
        filename: String,
        format: String,
        layerId: String,
    ): ByteArray = """
        {
          "schemaVersion": 1,
          "layerId": "$layerId",
          "book": {
            "fileHash": "$fileHash",
            "fileMd5": "$fileMd5",
            "filename": "$filename",
            "format": "$format",
            "chapterCount": 3
          },
          "generator": {
            "engine": "lm-studio",
            "model": "qwen3.8-9b-distill",
            "generatedAtMs": 1766150000000
          },
          "entries": [
            {
              "entryId": "ch0_10_window",
              "stage": 1,
              "kind": "word",
              "priority": 92,
              "audioRef": null,
              "chapterIdx": 0,
              "charOffset": 10,
              "lengthCp": 4,
              "sourceText": "окно",
              "targetText": "window",
              "lemma": "window",
              "textAnchor": { "prefix": "к ", "anchor": "окно и", "suffix": " в" },
              "gloss": { "ru": "окно", "hint": "сущ.", "ipa": "/ˈwɪn.doʊ/" },
              "checkPrompt": { "sentence": "She opened the ___.", "distractors": ["table", "river", "jacket"] }
            }
          ]
        }
    """.trimIndent().toByteArray(StandardCharsets.UTF_8)

    @Test
    fun readOnlyLayersDownloadDeferredRelinkAndEpubStaysOrphan() = runTest {
        val hashSha = "1".repeat(64)
        val md5Match = "2".repeat(32)
        val hashMd5 = "3".repeat(64)
        val hashName = "4".repeat(64)
        val hashEpub = "5".repeat(64)

        drive.putFolder("books-root", "layers-dir", LanguageSyncEngine.LAYERS_SUBFOLDER_NAME)
        drive.putFile("layers-dir", "f-sha", "$hashSha.layer.json", buildLayerJson(hashSha, "9".repeat(32), "other_a.fb2", "fb2.zip", "lay-sha"))
        drive.putFile("layers-dir", "f-md5", "$hashMd5.layer.json", buildLayerJson(hashMd5, md5Match, "other_b.fb2", "fb2", "lay-md5"))
        drive.putFile("layers-dir", "f-name", "$hashName.layer.json", buildLayerJson(hashName, "8".repeat(32), "matched.fb2", "fb2", "lay-name"))
        drive.putFile("layers-dir", "f-epub", "$hashEpub.layer.json", buildLayerJson(hashEpub, "7".repeat(32), "book.epub", "epub", "lay-epub"))

        val engine = LanguageSyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            libraryRepository = libRepoA,
            languageRepository = langRepoA,
            storage = storageA,
            isConnected = { drive.status().connected && drive.status().booksFolderId.isNotBlank() },
            deviceIdOverride = "android-a",
        )
        val res1 = engine.syncLanguage()
        assertTrue(res1.errors.isEmpty())
        assertEquals(4, res1.layersPulled)

        // All 4 layers arrive before books -> stored in AppStorage.layersDir as orphans.
        for (h in listOf(hashSha, hashMd5, hashName, hashEpub)) {
            val layer = langRepoA.getBookLayerByFileHash(h)
            assertNotNull(layer)
            assertEquals(BookLayerStatus.READY, layer?.status)
            assertNull(layer?.bookId)
            assertTrue(storageA.layerFile(h).isFile)
        }

        // Import matching books (including an epub record with matching filename to ensure epub layer is NEVER linked).
        val idSha = libRepoA.upsertBook(BookEntity(title = "SHA", author = "A", format = "fb2.zip", filePath = "a", fileHash = hashSha, fileMd5 = "diff", filename = "x.fb2.zip", addedAt = 1L))
        val idMd5 = libRepoA.upsertBook(BookEntity(title = "MD5", author = "A", format = "fb2", filePath = "b", fileHash = "c".repeat(64), fileMd5 = md5Match, filename = "y.fb2", addedAt = 1L))
        val idName = libRepoA.upsertBook(BookEntity(title = "NAME", author = "A", format = "fb2", filePath = "c", fileHash = "d".repeat(64), fileMd5 = "diff2", filename = "matched.fb2", addedAt = 1L))
        libRepoA.upsertBook(BookEntity(title = "EPUB", author = "A", format = "epub", filePath = "d", fileHash = hashEpub, fileMd5 = "7".repeat(32), filename = "book.epub", addedAt = 1L))

        val res2 = engine.syncLanguage()
        assertTrue(res2.errors.isEmpty())
        assertEquals(0, res2.layersPulled) // MD5 unchanged -> no re-download

        assertEquals(idSha, langRepoA.getBookLayerByFileHash(hashSha)?.bookId)
        assertEquals(idMd5, langRepoA.getBookLayerByFileHash(hashMd5)?.bookId)
        assertEquals(idName, langRepoA.getBookLayerByFileHash(hashName)?.bookId)
        assertNull(langRepoA.getBookLayerByFileHash(hashEpub)?.bookId) // EPUB must stay deferred!
    }

    @Test
    fun bookImporterRelinksDeferredLayerAfterImport() = runTest {
        val sampleFile = File(tempFolder.root, "sample_deferred.fb2")
        sampleFile.writeText(
            """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
              <description><title-info>
                <author><first-name>Иван</first-name><last-name>Тест</last-name></author>
                <book-title>Отложенный слой</book-title>
              </title-info></description>
              <body><section><title><p>Глава 1</p></title><p>Он подошёл к окну и посмотрел вниз.</p></section></body>
            </FictionBook>
            """.trimIndent(),
            StandardCharsets.UTF_8,
        )
        val hashes = com.myreader.app.parser.FileHasher.compute(sampleFile)
        drive.putFolder("books-root", "layers-dir", LanguageSyncEngine.LAYERS_SUBFOLDER_NAME)
        drive.putFile("layers-dir", "f-def", "${hashes.sha256}.layer.json", buildLayerJson(hashes.sha256, hashes.md5, sampleFile.name, "fb2", "lay-def"))

        val engine = LanguageSyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            libraryRepository = libRepoA,
            languageRepository = langRepoA,
            storage = storageA,
            isConnected = { drive.status().connected && drive.status().booksFolderId.isNotBlank() },
            deviceIdOverride = "android-imp",
        )
        val syncRes = engine.syncLanguage()
        assertEquals(1, syncRes.layersPulled)
        assertNull(langRepoA.getBookLayerByFileHash(hashes.sha256)?.bookId)

        val importer = BookImporter(storageA, libRepoA, languageRepository = langRepoA)
        val bookId = importer.importDownloadedBook(sampleFile, sampleFile.name)

        assertEquals(bookId, langRepoA.getBookLayerByFileHash(hashes.sha256)?.bookId)
    }

    @Test
    fun offlineConcurrentVocabMergeSelfEchoAndArchive() = runTest {
        val engineA = LanguageSyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            libraryRepository = libRepoA,
            languageRepository = langRepoA,
            storage = storageA,
            isConnected = { drive.status().connected && drive.status().booksFolderId.isNotBlank() },
            deviceIdOverride = "android-alpha",
        )
        val engineB = LanguageSyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            libraryRepository = libRepoB,
            languageRepository = langRepoB,
            storage = storageB,
            isConnected = { drive.status().connected && drive.status().booksFolderId.isNotBlank() },
            deviceIdOverride = "pc-beta",
        )
        val bookHash = "e".repeat(64)

        // Device A offline: exposure at 1000ms + hint_used at 2000ms
        langRepoA.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-a-1", lemma = "window", bookFileHash = bookHash, entryId = "ch0_10_window",
                type = VocabEventType.EXPOSURE, timestampMs = 1_000L, deviceId = "android-alpha",
            ),
            enqueueSync = true,
        )
        langRepoA.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-a-2", lemma = "window", bookFileHash = bookHash, entryId = "ch0_10_window",
                type = VocabEventType.HINT_USED, timestampMs = 2_000L, deviceId = "android-alpha",
            ),
            enqueueSync = true,
        )

        // Device B offline: colliding 24h exposure at 1500ms + second entry exposure at 3000ms + check_pass at 4000ms
        langRepoB.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-b-1", lemma = "window", bookFileHash = bookHash, entryId = "ch0_10_window",
                type = VocabEventType.EXPOSURE, timestampMs = 1_500L, deviceId = "pc-beta",
            ),
            enqueueSync = true,
        )
        langRepoB.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-b-2", lemma = "window", bookFileHash = bookHash, entryId = "ch0_90_window",
                type = VocabEventType.EXPOSURE, timestampMs = 3_000L, deviceId = "pc-beta",
            ),
            enqueueSync = true,
        )
        langRepoB.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-b-3", lemma = "window", bookFileHash = bookHash, entryId = "ch0_90_window",
                type = VocabEventType.CHECK_PASS, timestampMs = 4_000L, deviceId = "pc-beta",
            ),
            enqueueSync = true,
        )

        // 1. A pushes its batch.
        val rA1 = engineA.syncLanguage()
        assertTrue(rA1.errors.isEmpty())
        assertEquals(2, rA1.vocabPushed)
        assertEquals(0, rA1.vocabPulled)

        // 2. A syncs again -> self-echo protection keeps its batch untouched.
        val rSelf = engineA.syncLanguage()
        assertTrue(rSelf.errors.isEmpty())
        assertEquals(0, rSelf.vocabPulled)
        assertEquals(0, rSelf.vocabPushed)
        assertEquals(0, drive.moveCalls)

        // 3. B pulls A's batch, archives to processed/, pushes its batch.
        val rB1 = engineB.syncLanguage()
        assertTrue(rB1.errors.isEmpty())
        assertEquals(2, rB1.vocabPulled)
        assertEquals(3, rB1.vocabPushed)

        // 4. A pulls B's batch and archives it.
        val rA2 = engineA.syncLanguage()
        assertTrue(rA2.errors.isEmpty())
        assertEquals(3, rA2.vocabPulled)
        assertEquals(0, rA2.vocabPushed)

        val wordA = langRepoA.getVocabWord("window")!!
        val wordB = langRepoB.getVocabWord("window")!!
        assertEquals(VocabStatus.SILENT, wordA.status)
        assertEquals(1, wordA.quietMode)
        assertEquals(2, wordA.exposureCount)
        assertEquals(1, wordA.hintCount)
        assertEquals(1, wordA.checkPassCount)
        assertEquals(4_000L, wordA.lastEventAt)
        assertEquals("ev-b-3", wordA.lastEventUuid)

        // Strict deterministic convergence across devices.
        assertEquals(wordA.entityUuid, wordB.entityUuid)
        assertEquals(wordA.status, wordB.status)
        assertEquals(wordA.quietMode, wordB.quietMode)
        assertEquals(wordA.exposureCount, wordB.exposureCount)
        assertEquals(wordA.cycleExposures, wordB.cycleExposures)
        assertEquals(wordA.streakWithoutHint, wordB.streakWithoutHint)
        assertEquals(wordA.hintCount, wordB.hintCount)
        assertEquals(wordA.checkPassCount, wordB.checkPassCount)
        assertEquals(wordA.checkFailCount, wordB.checkFailCount)
        assertEquals(wordA.checkSkipCount, wordB.checkSkipCount)
        assertEquals(wordA.lastSeenAt, wordB.lastSeenAt)
        assertEquals(wordA.lastEventAt, wordB.lastEventAt)
        assertEquals(wordA.lastEventUuid, wordB.lastEventUuid)

        val vocabDir = drive.listChildren("books-root", onlyFolders = true)
            .first { it.name == LanguageSyncEngine.VOCAB_SUBFOLDER_NAME }
        val vocabChildren = drive.listChildren(vocabDir.id, onlyFolders = false)
        assertTrue(vocabChildren.none { !it.isFolder && it.name.endsWith(".json") })
        val processedDir = vocabChildren.first { it.isFolder && it.name == LanguageSyncEngine.PROCESSED_SUBFOLDER_NAME }
        val archived = drive.listChildren(processedDir.id, onlyFolders = false)
        assertEquals(2, archived.size)
        val decoded = LanguageSyncEngine.syncJson.decodeFromString(
            VocabSyncPacket.serializer(),
            String(drive.downloadBytes(archived.first().id, 1024 * 1024), StandardCharsets.UTF_8),
        )
        assertEquals(1, decoded.schemaVersion)
        assertTrue(decoded.packetUuid.isNotBlank())
        assertTrue(decoded.deviceId.isNotBlank())
    }

    @Test
    fun uploadFailureRetainsVocabQueueAndRetries() = runTest {
        langRepoA.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-retry-1", lemma = "door", bookFileHash = "f".repeat(64), entryId = "ch0_5_door",
                type = VocabEventType.EXPOSURE, timestampMs = 10_000L, deviceId = "android-retry",
            ),
            enqueueSync = true,
        )
        drive.failNextUpload = true

        val engine = LanguageSyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            libraryRepository = libRepoA,
            languageRepository = langRepoA,
            storage = storageA,
            isConnected = { drive.status().connected && drive.status().booksFolderId.isNotBlank() },
            deviceIdOverride = "android-retry",
        )
        val failRes = engine.syncLanguage()
        assertTrue(failRes.errors.isNotEmpty())
        assertEquals(0, failRes.vocabPushed)
        val pending = langRepoA.getPendingVocabSyncQueue()
        assertEquals(1, pending.size)
        assertEquals(1, pending[0].attempts)
        assertTrue(pending[0].lastError.contains("network offline"))

        val okRes = engine.syncLanguage()
        assertTrue(okRes.errors.isEmpty())
        assertEquals(1, okRes.vocabPushed)
        assertTrue(langRepoA.getPendingVocabSyncQueue().isEmpty())
    }
}
