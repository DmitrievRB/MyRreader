package com.myreader.app.sync

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.parser.FileHasher
import com.myreader.app.sync.transport.GoogleDriveTransport
import com.myreader.app.sync.transport.RemoteStateStore
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

private class FakeDriveApi : DriveApi {
    var statusState = DriveSyncStatus(
        hasCredentials = true,
        connected = true,
        booksFolderId = "books-root",
    )
    val folders = linkedMapOf<String, MutableList<DriveFile>>()
    val contents = linkedMapOf<String, ByteArray>()
    var failNextUpload = false
    var updateCalls = 0
    var uploadCalls = 0
    var deleteCalls = 0

    override fun status(): DriveSyncStatus = statusState

    override suspend fun ensureValidToken(): String = "fake-token"

    override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> {
        val list = folders[folderId].orEmpty()
        return if (onlyFolders) list.filter { it.isFolder } else list.toList()
    }

    override suspend fun getFile(fileId: String): DriveFile {
        return folders.values.flatten().firstOrNull { it.id == fileId }
            ?: DriveFile(id = fileId, name = "$fileId.fb2")
    }

    override suspend fun browseFolder(folderId: String): FolderListing {
        val cur = DriveFile(id = folderId, name = folderId, isFolder = true)
        val children = listChildren(folderId)
        return FolderListing(cur, listOf(DriveBreadcrumb(folderId, folderId)), children.filter { it.isFolder }, children.filter { !it.isFolder })
    }

    override suspend fun createFolder(parentId: String, name: String): DriveFile {
        val f = DriveFile(id = "fld-$name", name = name, isFolder = true, parents = listOf(parentId))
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
        uploadCalls++
        val id = "drv-$name"
        val df = DriveFile(
            id = id,
            name = name,
            size = bytes.size.toLong(),
            md5Checksum = md5Hex(bytes),
            parents = listOf(parentId),
        )
        contents[id] = bytes.copyOf()
        folders.getOrPut(parentId) { mutableListOf() }.removeAll { it.name == name }
        folders.getOrPut(parentId) { mutableListOf() }.add(df)
        return df
    }

    override suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String): DriveFile {
        return uploadNewFile(parentId, remoteName, mimeType, localFile.readBytes())
    }

    override suspend fun updateFileContent(fileId: String, newName: String?, mimeType: String, bytes: ByteArray): DriveFile {
        if (failNextUpload) {
            failNextUpload = false
            error("network offline")
        }
        updateCalls++
        contents[fileId] = bytes.copyOf()
        return DriveFile(id = fileId, name = newName ?: fileId, size = bytes.size.toLong(), md5Checksum = md5Hex(bytes))
    }

    override suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String?): DriveFile {
        if (failNextUpload) {
            failNextUpload = false
            error("network offline")
        }
        var target: DriveFile? = null
        if (removeParentId.isNotBlank()) {
            folders[removeParentId]?.let { list ->
                val idx = list.indexOfFirst { it.id == fileId }
                if (idx >= 0) target = list.removeAt(idx)
            }
        }
        if (target == null) {
            folders.values.forEach { list ->
                val idx = list.indexOfFirst { it.id == fileId }
                if (idx >= 0) target = list.removeAt(idx)
            }
        }
        val base = target ?: DriveFile(id = fileId, name = fileId)
        val moved = base.copy(
            name = newName?.takeIf { it.isNotBlank() } ?: base.name,
            parents = listOf(addParentId),
        )
        folders.getOrPut(addParentId) { mutableListOf() }.add(moved)
        return moved
    }

    override suspend fun deleteFile(fileId: String) {
        deleteCalls++
        contents.remove(fileId)
        folders.values.forEach { list -> list.removeAll { it.id == fileId } }
    }

    fun putFile(folderId: String, id: String, name: String, bytes: ByteArray) {
        val df = DriveFile(id = id, name = name, size = bytes.size.toLong(), md5Checksum = md5Hex(bytes), parents = listOf(folderId))
        contents[id] = bytes.copyOf()
        folders.getOrPut(folderId) { mutableListOf() }.add(df)
    }

    fun putFolder(parentId: String, id: String, name: String) {
        folders.getOrPut(parentId) { mutableListOf() }.add(DriveFile(id = id, name = name, isFolder = true, parents = listOf(parentId)))
    }

    private fun md5Hex(bytes: ByteArray): String {
        val d = MessageDigest.getInstance("MD5").digest(bytes)
        return d.joinToString("") { "%02x".format(it) }
    }
}

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class SyncEngineTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository
    private lateinit var storage: AppStorage
    private lateinit var importer: BookImporter
    private lateinit var drive: FakeDriveApi
    private lateinit var engine: SyncEngine

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LibraryRepository(db)
        storage = AppStorage(tempFolder.newFolder("files"), tempFolder.newFolder("cache")).apply {
            ensureDirectories()
        }
        importer = BookImporter(storage, repo)
        drive = FakeDriveApi()
        val stateStore = RemoteStateStore(db.remoteStateDao())
        engine = SyncEngine(
            transport = GoogleDriveTransport(
                drive = drive,
                rootIdProvider = { drive.status().booksFolderId },
                providerIdStore = stateStore,
            ),
            repository = repo,
            storage = storage,
            bookImporter = importer,
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
            remoteStateStore = stateStore,
        )
    }

    @After
    fun tearDown() {
        db.close()
    }

    private fun sampleFb2Bytes(title: String): ByteArray {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
              <description><title-info>
                <author><first-name>Иван</first-name><last-name>Тестов</last-name></author>
                <book-title>$title</book-title>
              </title-info></description>
              <body>
                <section><title><p>Глава 1</p></title><p>${"Первый абзац книги. ".repeat(15)}</p></section>
                <section><title><p>Глава 2</p></title><p>${"Второй абзац книги. ".repeat(15)}</p></section>
              </body>
            </FictionBook>
        """.trimIndent()
        return xml.toByteArray(StandardCharsets.UTF_8)
    }

    @Test
    fun twoPhaseSyncHandlesCachePoBackupsSingleActivePoAndOfflineQueue() = runTest {
        // Local book A: read locally up to 60%, newer than remote .po
        val localFileA = storage.bookFile("local_book.fb2").apply { writeBytes(sampleFb2Bytes("Локальная книга")) }
        val hashesA = FileHasher.compute(localFileA)
        val bookAId = repo.upsertBook(
            BookEntity(
                title = "Локальная книга",
                author = "Иван Тестов",
                format = "fb2",
                filePath = localFileA.absolutePath,
                fileHash = hashesA.sha256,
                fileMd5 = hashesA.md5,
                filename = "local_book.fb2",
                chapterIdx = 1,
                charOffset = 50,
                progressPercent = 60.0,
                syncTimestampMs = 2_000_000L,
                addedAt = 1_000_000L,
            )
        )

        // Cloud setup: Books/.myreader_positions has an older .po for local_book.fb2 and a newer .po for remote_book.fb2
        drive.putFolder("books-root", "pos-dir", SyncEngine.POSITIONS_SUBFOLDER_NAME)
        drive.putFile("pos-dir", "po-a", "local_book.fb2.po", "1500000*0@0#10:15.0%".toByteArray())
        drive.putFile("pos-dir", "po-b", "remote_book.fb2.po", "2500000*1@0#20:55.0%".toByteArray())
        drive.putFile("books-root", "drv-remote-b", "remote_book.fb2", sampleFb2Bytes("Облачная книга"))
        drive.putFile("books-root", "drv-manual-c", "manual_only.fb2", sampleFb2Bytes("Ручная книга"))

        repo.saveSyncPreferences(com.myreader.app.data.model.SyncPreferences(autoDownloadMode = "po_only"))
        val summary = engine.syncAll("test")

        assertEquals(1, summary.uploaded) // local_book.fb2 uploaded
        assertEquals(1, summary.downloaded) // remote_book.fb2 auto-downloaded because it has .po
        assertEquals(1, summary.remoteOnlyCount) // manual_only.fb2 stays in remote_books
        assertEquals(1, summary.positionsPulled) // remote_book.fb2 got newer .po (ts 2500000 > 2000000)

        // Verify remote_books contains only manual_only.fb2
        val remoteList = repo.getRemoteBooks()
        assertEquals(1, remoteList.size)
        assertEquals("manual_only.fb2", remoteList.first().name)

        // Verify local_book.fb2 got linked to Drive, and old .po was pruned (single active .po rule)
        val reloadedA = repo.getBookById(bookAId)!!
        assertTrue(reloadedA.driveFileId.isNotBlank())
        assertEquals("", reloadedA.poFileId)
        assertEquals(1, drive.deleteCalls) // po-a deleted on Drive
        assertTrue(storage.poBackupsDir.listFiles()?.isNotEmpty() == true)

        val importedB = repo.findByFilename("remote_book.fb2")
        assertNotNull(importedB)
        assertEquals(55.0, importedB!!.progressPercent, 0.01)
        assertEquals("po-b", importedB.poFileId)
        assertTrue(repo.getReadingHistory(importedB.id).any { it.source == "moon_sync" })

        // Simulate offline close on book A -> enqueues push_po
        repo.updateReadingProgress(
            bookId = bookAId,
            chapterIdx = 1,
            charOffset = 120,
            selector = TextQuoteSelector(prefix = "p", anchor = "Второй абзац", suffix = "s"),
            progressPercent = 72.5,
            timestampMs = 3_000_000L,
        )
        drive.failNextUpload = true
        val pushedImmediately = engine.syncBookOnClose(bookAId)
        assertFalse(pushedImmediately)
        assertEquals(1, repo.getPendingSyncQueue().size)

        // Next sync flushes offline queue and updates .po without errors
        val summary2 = engine.syncAll("reconnect")
        assertEquals(1, summary2.queueFlushed)
        assertEquals(0, summary2.queueRemaining)
        assertEquals(0, repo.getPendingSyncQueue().size)
        assertTrue(String(drive.contents["drv-local_book.fb2.po"]!!).contains("72.5%"))
    }

    @Test
    fun sidecarEnvelopeSyncsTextQuoteSelectorAndBookmarksWithTombstones() = runTest {
        val bookFile = storage.bookFile("synced.fb2").apply { writeBytes(sampleFb2Bytes("Синхр книга")) }
        val hashes = FileHasher.compute(bookFile)
        val bookId = repo.upsertBook(
            BookEntity(
                title = "Синхр книга",
                format = "fb2",
                filePath = bookFile.absolutePath,
                fileHash = hashes.sha256,
                fileMd5 = hashes.md5,
                filename = "synced.fb2",
                chapterIdx = 0,
                charOffset = 10,
                progressPercent = 10.0,
                syncTimestampMs = 1_000L,
                addedAt = 1_000L,
            )
        )
        val bmLocalId = repo.addBookmark(
            bookId = bookId,
            chapterIdx = 0,
            charOffset = 10,
            selector = TextQuoteSelector(prefix = "pre", anchor = "anc", suffix = "suf"),
            excerpt = "Цитата 1",
            note = "Заметка 1",
            progressPercent = 10.0,
            nowMs = 2_000L,
        )

        // Remote sidecar already has a newer TextQuoteSelector and another bookmark + tombstone for deleted bookmark
        val remoteEnv = MyReaderSyncEnvelope(
            schemaVersion = 1,
            updatedAtMs = 5_000L,
            positions = listOf(
                SyncedBookAnchor(
                    fileMd5 = hashes.md5,
                    filename = "synced.fb2",
                    syncTimestampMs = 4_000L,
                    chapterIdx = 1,
                    charOffset = 30,
                    progressPercent = 62.0,
                    textAnchor = TextQuoteSelector(prefix = "Второй ", anchor = "абзац книги", suffix = "."),
                )
            ),
            bookmarks = listOf(
                SyncedBookmark(
                    syncId = "remote-bm-1",
                    bookMd5 = hashes.md5,
                    bookFilename = "synced.fb2",
                    chapterIdx = 1,
                    charOffset = 40,
                    textAnchor = TextQuoteSelector(anchor = "удалённая или новая"),
                    excerpt = "Облачная закладка",
                    progressPercent = 63.0,
                    createdAt = 3_000L,
                    updatedAt = 3_500L,
                )
            ),
        )
        val testJson = Json { ignoreUnknownKeys = true; encodeDefaults = true }
        val envJson = testJson.encodeToString(MyReaderSyncEnvelope.serializer(), remoteEnv)
        drive.putFile("books-root", "env-1", SyncEngine.SYNC_ENVELOPE_FILENAME, envJson.toByteArray(StandardCharsets.UTF_8))

        val summary = engine.syncAll("sidecar")
        assertTrue(summary.bookmarksSynced >= 2)

        val updatedBook = repo.getBookById(bookId)!!
        assertEquals(1, updatedBook.chapterIdx)
        assertEquals(62.0, updatedBook.progressPercent, 0.01)
        assertTrue(updatedBook.textAnchorJson.contains("абзац книги"))

        val allBookmarks = repo.getBookmarks(bookId)
        assertEquals(2, allBookmarks.size)
        assertTrue(allBookmarks.any { it.syncId == "remote-bm-1" })

        // Delete local bookmark -> next sync propagates tombstone into sidecar envelope
        repo.deleteBookmark(bmLocalId)
        val localBmSyncId = allBookmarks.first { it.id == bmLocalId }.syncId
        engine.syncAll("tombstone")

        val pushedEnv = testJson.decodeFromString(
            MyReaderSyncEnvelope.serializer(),
            String(drive.contents["env-1"]!!, StandardCharsets.UTF_8),
        )
        val deletedRemote = pushedEnv.bookmarks.firstOrNull { it.syncId == localBmSyncId }
        assertNotNull(deletedRemote)
        assertTrue(deletedRemote!!.deletedAt > 0L)
        assertNull(repo.getBookmarks(bookId).firstOrNull { it.syncId == localBmSyncId })
    }

    @Test
    fun booksPositionsSubfolderIsUsedByDefault() = runTest {
        val localFile = storage.bookFile("book_one.fb2").apply { writeBytes(sampleFb2Bytes("Книга один")) }
        val hashes = FileHasher.compute(localFile)
        val bookId = repo.upsertBook(
            BookEntity(
                title = "Книга один",
                author = "Автор",
                format = "fb2",
                filePath = localFile.absolutePath,
                fileHash = hashes.sha256,
                fileMd5 = hashes.md5,
                filename = "book_one.fb2",
                chapterIdx = 1,
                charOffset = 42,
                progressPercent = 48.0,
                syncTimestampMs = 5_000_000L,
                addedAt = 1_000_000L,
            )
        )

        drive.putFile("books-root", "drv-cloud-1", "cloud_all_1.fb2", sampleFb2Bytes("Облачная 1"))
        drive.putFile("books-root", "drv-cloud-2", "cloud_all_2.fb2", sampleFb2Bytes("Облачная 2"))

        // Default autoDownloadMode = "all" downloads the entire library at once and stores .po in Books/.myreader_positions/
        val summary = engine.syncAll("full_sync")
        assertEquals(2, summary.downloaded)
        assertEquals(0, summary.remoteOnlyCount)
        assertEquals(1, summary.positionsPushed)

        val subFolders = drive.listChildren("books-root", onlyFolders = true)
        val posFolder = subFolders.firstOrNull { it.name == SyncEngine.POSITIONS_SUBFOLDER_NAME }
        assertNotNull(posFolder)

        val poFiles = drive.listChildren(posFolder!!.id, onlyFolders = false)
        assertTrue(poFiles.any { it.name == "book_one.fb2.po" })
        assertTrue(String(drive.contents["drv-book_one.fb2.po"]!!).contains("48.0%"))
        assertNotNull(repo.getBookById(bookId)?.poFileId?.takeIf { it.isNotBlank() })
    }

    @Test
    fun syncAllDownloadsLibraryCatalogAndUpdatesBookTags() = runTest {
        val bookFile = storage.bookFile("tagged_book.fb2").apply { writeBytes(sampleFb2Bytes("Книга с тегами")) }
        val hashes = FileHasher.compute(bookFile)
        val bookId = repo.upsertBook(
            BookEntity(
                title = "Книга с тегами",
                author = "Автор",
                format = "fb2",
                filePath = bookFile.absolutePath,
                fileHash = hashes.sha256,
                fileMd5 = hashes.md5,
                filename = "tagged_book.fb2",
                addedAt = 1_000_000L,
            )
        )

        val catalogJson = """
            {
              "Books": [
                {
                  "FileName": "tagged_book.fb2",
                  "CatalogGenres": ["sf_fantasy", "sf_litrpg"],
                  "TagsRu": ["подземелья", "система"],
                  "SettingToneRu": ["тёмное фэнтези"],
                  "DescriptionRu": "Аннотация из каталога"
                }
              ]
            }
        """.trimIndent().toByteArray(StandardCharsets.UTF_8)
        drive.putFile("books-root", "drv-catalog", "library_catalog.json", catalogJson)

        val summary = engine.syncAll("catalog_sync")
        assertTrue(summary.errors.isEmpty())

        val updated = repo.getBookById(bookId)!!
        val tags = com.myreader.app.library.LibraryCatalogHelper.parseBookTags(updated)
        assertEquals(
            listOf("фэнтези", "ЛитРПГ", "подземелья", "система", "тёмное фэнтези"),
            tags,
        )
        assertEquals("Аннотация из каталога", updated.descriptionRu)
    }
}
