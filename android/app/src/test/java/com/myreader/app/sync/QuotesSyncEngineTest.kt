package com.myreader.app.sync

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.CreateQuoteRequest
import com.myreader.app.data.model.CreateTagAnchorRequest
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteStatus
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.model.UpdateQuoteRequest
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.sync.transport.GoogleDriveTransport
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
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

private class QuotesFakeDriveApi : DriveApi {
    var statusState = DriveSyncStatus(
        hasCredentials = true,
        connected = true,
        booksFolderId = "books-root",
    )
    val folders = linkedMapOf<String, MutableList<DriveFile>>()
    val contents = linkedMapOf<String, ByteArray>()
    var failNextUpload = false
    var failAllUploads = false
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
        if (failAllUploads) error("network offline")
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
        if (failAllUploads) error("network offline")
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
        if (failNextUpload) {
            failNextUpload = false
            error("network offline")
        }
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
class QuotesSyncEngineTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var dbA: MyReaderDatabase
    private lateinit var dbB: MyReaderDatabase
    private lateinit var libRepoA: LibraryRepository
    private lateinit var libRepoB: LibraryRepository
    private lateinit var quotesRepoA: QuotesRepository
    private lateinit var quotesRepoB: QuotesRepository
    private lateinit var storageA: AppStorage
    private lateinit var storageB: AppStorage
    private lateinit var drive: QuotesFakeDriveApi

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        dbA = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java).allowMainThreadQueries().build()
        dbB = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java).allowMainThreadQueries().build()
        libRepoA = LibraryRepository(dbA)
        libRepoB = LibraryRepository(dbB)
        quotesRepoA = QuotesRepository(dbA)
        quotesRepoB = QuotesRepository(dbB)
        storageA = AppStorage(tempFolder.newFolder("filesA"), tempFolder.newFolder("cacheA")).apply { ensureDirectories() }
        storageB = AppStorage(tempFolder.newFolder("filesB"), tempFolder.newFolder("cacheB")).apply { ensureDirectories() }
        drive = QuotesFakeDriveApi()
    }

    @After
    fun tearDown() {
        dbA.close()
        dbB.close()
    }

    private fun resolveFixtureDir(): File {
        val candidates = listOf(
            File("testdata/quotes_fixture"),
            File("../testdata/quotes_fixture"),
            File("../../testdata/quotes_fixture"),
        )
        return candidates.firstOrNull { it.exists() && it.isDirectory }
            ?: error("Could not locate testdata/quotes_fixture from ${File(".").absolutePath}")
    }

    @Test
    fun fixtureSyncPacketsAreIdempotentWithTombstonesAndArchiveToProcessed() = runTest {
        val fixtureDir = resolveFixtureDir()
        val packetFiles = File(fixtureDir, "sync_packets")
            .listFiles { f -> f.isFile && f.name.endsWith(".json") }
            ?.sortedBy { it.name }
            .orEmpty()
        assertTrue(packetFiles.size >= 4)

        val bookId = libRepoA.upsertBook(
            BookEntity(
                title = "Записки о доверии, стойкости и путях",
                author = "Алексей Архивариус",
                format = "fb2",
                filePath = File(fixtureDir, "sample_quotes_book.fb2").absolutePath,
                fileHash = "hash-fixture",
                fileMd5 = "fixture-md5-001",
                filename = "sample_quotes_book.fb2",
                addedAt = 1_000L,
            )
        )

        drive.putFolder("books-root", "quotes-dir", QuotesSyncEngine.QUOTES_SUBFOLDER_NAME)
        packetFiles.forEachIndexed { idx, file ->
            drive.putFile("quotes-dir", "pkt-$idx", file.name, file.readBytes())
        }

        val engine = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoA,
            storage = storageA,
            bookImporter = BookImporter(storageA, libRepoA, quotesRepoA),
            quotesRepository = quotesRepoA,
            quotesDeviceIdOverride = "android-test-a",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val sum1 = engine.syncAll("fixture")
        assertTrue("unexpected errors: ${sum1.errors}", sum1.errors.isEmpty())
        assertTrue(sum1.quotesPulled >= 3)

        val active = quotesRepoA.getQuotesForBook(bookId)
        assertEquals(1, active.size)
        assertEquals("22222222-2222-4222-8222-222222222202", active.first().quote.uuid)
        assertEquals(QuoteStatus.INBOX, active.first().quote.status)
        assertEquals(listOf("дружба"), active.first().tags.map { it.normalizedName })

        val deleted = quotesRepoA.getQuoteByUuid("11111111-1111-4111-8111-111111111101")
        assertNotNull(deleted)
        assertTrue(deleted!!.quote.deletedAt > 0L)

        val anchor = quotesRepoA.getAllActiveTags().firstOrNull { it.normalizedName == "агорафобия" }
        assertNotNull(anchor)
        assertEquals(1, anchor!!.isAnchor)
        assertEquals(bookId, anchor.anchorBookId)

        val activeRemote = drive.listChildren("quotes-dir", onlyFolders = false)
        assertTrue(activeRemote.none { !it.isFolder && it.name.endsWith(".json") })
        val processedFolder = activeRemote.firstOrNull { it.isFolder && it.name == QuotesSyncEngine.PROCESSED_SUBFOLDER_NAME }
        assertNotNull(processedFolder)
        assertEquals(packetFiles.size, drive.listChildren(processedFolder!!.id, onlyFolders = false).size)

        // Put stale upsert back and verify tombstone is NOT resurrected and re-sync is idempotent
        val staleFile = File(fixtureDir, "sync_packets/quote_11111111-1111-4111-8111-111111111101.json")
        drive.putFile("quotes-dir", "pkt-stale", "quote_11111111-1111-4111-8111-111111111101_stale.json", staleFile.readBytes())
        val sum2 = engine.syncQuotesOnly()
        assertTrue(sum2.errors.isEmpty())
        assertEquals(0, sum2.quotesPulled)
        assertEquals(1, quotesRepoA.getQuotesForBook(bookId).size)
    }

    @Test
    fun twoDevicesOfflineEditsBookmarksTagAnchorsAndRetryConvergeWithoutDuplicates() = runTest {
        val bookEntity = BookEntity(
            title = "Общая книга",
            author = "Автор",
            format = "fb2",
            filePath = File(tempFolder.root, "shared.fb2").absolutePath,
            fileHash = "sha-shared",
            fileMd5 = "md5-shared-001",
            filename = "shared.fb2",
            addedAt = 1_000L,
        )
        val bookIdA = libRepoA.upsertBook(bookEntity)
        val bookIdB = libRepoB.upsertBook(bookEntity)

        val engA = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoA,
            storage = storageA,
            bookImporter = BookImporter(storageA, libRepoA, quotesRepoA),
            quotesRepository = quotesRepoA,
            quotesDeviceIdOverride = "pc-sim-1",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )
        val engB = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoB,
            storage = storageB,
            bookImporter = BookImporter(storageB, libRepoB, quotesRepoB),
            quotesRepository = quotesRepoB,
            quotesDeviceIdOverride = "android-sim-2",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val qA = quotesRepoA.createQuote(
            CreateQuoteRequest(
                bookId = bookIdA,
                bookFileMd5 = bookEntity.fileMd5,
                bookFilename = bookEntity.filename,
                bookTitle = bookEntity.title,
                bookAuthor = bookEntity.author,
                kind = QuoteKind.QUOTE,
                role = QuoteRole.YELLOW,
                text = "Мысль с устройства А",
                comment = "Комментарий А",
                chapterIdx = 0,
                charOffset = 100,
                progressPercent = 12.0,
                tags = listOf("Философия"),
            )
        )
        val bmIdA = libRepoA.addBookmark(
            bookId = bookIdA,
            chapterIdx = 0,
            charOffset = 50,
            selector = TextQuoteSelector(anchor = "Начало"),
            excerpt = "Начало",
            note = "Закладка А",
            progressPercent = 5.0,
        )
        val bmSyncIdA = libRepoA.getBookmarks(bookIdA).first { it.id == bmIdA }.syncId

        // Offline close on A queues retry when upload fails, then succeeds on reconnect
        drive.failAllUploads = true
        val closedOk = engA.syncBookOnClose(bookIdA)
        assertFalse(closedOk)
        assertEquals(2, quotesRepoA.getPendingSyncQueue().size)

        drive.failAllUploads = false
        val pushResA = engA.syncQuotesOnly()
        assertTrue(pushResA.errors.isEmpty())
        assertEquals(2, pushResA.quotesPushed)
        assertEquals(0, quotesRepoA.getPendingSyncQueue().size)

        // Self-echo guard: A re-syncs before B arrives -> 0 pulled, packets remain for B
        val echoResA = engA.syncQuotesOnly()
        assertEquals(0, echoResA.quotesPulled)
        assertEquals(0, echoResA.quotesPushed)

        // B syncs -> gets quote & bookmark
        val pullResB = engB.syncQuotesOnly()
        assertTrue(pullResB.errors.isEmpty())
        assertEquals(2, pullResB.quotesPulled)
        val quotesB = quotesRepoB.getQuotesForBook(bookIdB)
        assertEquals(1, quotesB.size)
        assertEquals(qA.quote.uuid, quotesB.first().quote.uuid)
        val bmsB = libRepoB.getBookmarks(bookIdB)
        assertEquals(1, bmsB.size)
        assertEquals(bmSyncIdA, bmsB.first().syncId)

        // Concurrent offline edits:
        // B updates quote + deletes bookmark; A creates tag anchor on same normalized tag + new quote
        quotesRepoB.updateQuote(
            UpdateQuoteRequest(
                id = quotesB.first().quote.id,
                role = QuoteRole.GREEN,
                comment = "Правка с Б",
                status = QuoteStatus.PROCESSED,
                tags = listOf("философия", "практика"),
            )
        )
        libRepoB.deleteBookmark(bmsB.first().id)

        quotesRepoA.createTagAnchor(
            CreateTagAnchorRequest(
                name = "Философия",
                anchorBookId = bookIdA,
                anchorBookMd5 = bookEntity.fileMd5,
                anchorChapterIdx = 1,
                anchorCharOffset = 40,
                anchorExcerpt = "философия",
            )
        )
        quotesRepoA.createQuote(
            CreateQuoteRequest(
                bookId = bookIdA,
                bookFileMd5 = bookEntity.fileMd5,
                bookFilename = bookEntity.filename,
                bookTitle = bookEntity.title,
                bookAuthor = bookEntity.author,
                kind = QuoteKind.QUOTE,
                role = QuoteRole.RED,
                text = "Вторая мысль с А",
                tags = listOf("практика"),
            )
        )

        val pushB = engB.syncQuotesOnly()
        assertEquals(2, pushB.quotesPushed)
        val syncA = engA.syncQuotesOnly()
        assertEquals(2, syncA.quotesPulled)
        assertEquals(2, syncA.quotesPushed)
        val finalB = engB.syncQuotesOnly()
        assertEquals(2, finalB.quotesPulled)

        assertEquals(2, quotesRepoA.getQuotesForBook(bookIdA).size)
        assertEquals(2, quotesRepoB.getQuotesForBook(bookIdB).size)
        assertEquals("Правка с Б", quotesRepoA.getQuoteByUuid(qA.quote.uuid)!!.quote.comment)
        assertEquals(0, libRepoA.getBookmarks(bookIdA).size)
        assertTrue(quotesRepoB.getAllActiveTags().any { it.normalizedName == "философия" && it.isAnchor == 1 && it.anchorBookId == bookIdB })
    }

    @Test
    fun orphanQuotesRelinkAutomaticallyWhenBookIsImportedLater() = runTest {
        val fixtureDir = resolveFixtureDir()
        val fb2File = File(fixtureDir, "sample_quotes_book.fb2")
        val pktFile = File(fixtureDir, "sync_packets/quote_22222222-2222-4222-8222-222222222202.json")

        drive.putFolder("books-root", "quotes-dir", QuotesSyncEngine.QUOTES_SUBFOLDER_NAME)
        drive.putFile("quotes-dir", "pkt-orphan", pktFile.name, pktFile.readBytes())

        val importer = BookImporter(storageA, libRepoA, quotesRepoA)
        val eng = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoA,
            storage = storageA,
            bookImporter = importer,
            quotesRepository = quotesRepoA,
            quotesDeviceIdOverride = "android-orphan",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val res = eng.syncQuotesOnly()
        assertEquals(1, res.quotesPulled)
        val orphanBefore = quotesRepoA.getQuoteByUuid("22222222-2222-4222-8222-222222222202")
        assertNotNull(orphanBefore)
        assertEquals(null, orphanBefore!!.quote.bookId)

        // Import the book later -> BookImporter triggers relinkOrphanQuotesAndAnchors()
        val importedBookId = importer.importDownloadedBook(fb2File, "sample_quotes_book.fb2")
        val linkedQuotes = quotesRepoA.getQuotesForBook(importedBookId)
        assertEquals(1, linkedQuotes.size)
        assertEquals("22222222-2222-4222-8222-222222222202", linkedQuotes.first().quote.uuid)
    }

    @Test
    fun recoversProcessedHistoryOnceWhenLocalQuotesEmptyWithoutDeletingArchive() = runTest {
        val fixtureDir = resolveFixtureDir()
        val packetFiles = File(fixtureDir, "sync_packets")
            .listFiles { f -> f.isFile && f.name.endsWith(".json") }
            ?.sortedBy { it.name }
            .orEmpty()
        assertTrue(packetFiles.size >= 4)

        val bookId = libRepoA.upsertBook(
            BookEntity(
                title = "Записки о доверии, стойкости и путях",
                author = "Алексей Архивариус",
                format = "fb2",
                filePath = File(fixtureDir, "sample_quotes_book.fb2").absolutePath,
                fileHash = "hash-fixture-recover",
                fileMd5 = "fixture-md5-001",
                filename = "sample_quotes_book.fb2",
                addedAt = 1_000L,
            )
        )

        drive.putFolder("books-root", "quotes-dir", QuotesSyncEngine.QUOTES_SUBFOLDER_NAME)
        drive.putFolder("quotes-dir", "processed-dir", QuotesSyncEngine.PROCESSED_SUBFOLDER_NAME)
        packetFiles.forEachIndexed { idx, file ->
            drive.putFile("processed-dir", "arch-$idx", file.name, file.readBytes())
        }

        val eng = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoA,
            storage = storageA,
            bookImporter = BookImporter(storageA, libRepoA, quotesRepoA),
            quotesRepository = quotesRepoA,
            quotesDeviceIdOverride = "android-fresh",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val first = eng.syncQuotesOnly()
        assertTrue("expected recovered packets, got ${first.quotesPulled}", first.quotesPulled >= 3)
        assertTrue("unexpected errors: ${first.errors}", first.errors.isEmpty())
        assertEquals(packetFiles.size, drive.listChildren("processed-dir", onlyFolders = false).size)

        val activeQuotes = quotesRepoA.getQuotesForBook(bookId)
        assertEquals(1, activeQuotes.size)
        assertEquals("22222222-2222-4222-8222-222222222202", activeQuotes.first().quote.uuid)
        val deleted = quotesRepoA.getQuoteByUuid("11111111-1111-4111-8111-111111111101")
        assertNotNull(deleted)
        assertTrue(deleted!!.quote.deletedAt > 0L)
        val anchor = quotesRepoA.getAllActiveTags().firstOrNull { it.normalizedName == "агорафобия" }
        assertNotNull(anchor)
        assertEquals(bookId, anchor!!.anchorBookId)
        assertEquals("1", libRepoA.getSettingValue(QuotesSyncEngine.KEY_QUOTES_PROCESSED_RECOVERED))

        // Wipe local quotes completely -> second sync must NOT re-import processed/ because recovery is one-time
        for (q in quotesRepoA.getAllActiveQuotes()) {
            dbA.quoteDao().deleteQuoteHard(q.quote.id)
        }
        dbA.quoteDao().deleteQuoteHard(deleted.quote.id)
        assertEquals(0, quotesRepoA.getTotalQuotesCount())
        val second = eng.syncQuotesOnly()
        assertEquals(0, second.quotesPulled)
        assertEquals(0, quotesRepoA.getTotalQuotesCount())
        assertEquals(packetFiles.size, drive.listChildren("processed-dir", onlyFolders = false).size)
    }

    @Test
    fun ensureBookmarksSeededForTransportSeedsExistingBookmarkOnce() = runTest {
        val bookId = libRepoA.upsertBook(
            BookEntity(
                title = "Путь Строителя 5",
                author = "Алексей Ковтунов",
                format = "fb2.zip",
                filePath = File(tempFolder.root, "builder5.fb2.zip").absolutePath,
                fileHash = "sha-builder5",
                fileMd5 = "c06333b02a4379eda66656df940f3dea",
                filename = "Путь Строителя 5.fb2.zip",
                addedAt = 1_000L,
            )
        )
        libRepoA.addBookmark(
            bookId = bookId,
            chapterIdx = 0,
            charOffset = 17562,
            selector = TextQuoteSelector(anchor = "обрёл обратно в дом"),
            excerpt = "обрёл обратно в дом",
            progressPercent = 4.34,
        )
        // Simulate switching to a new transport after previous queue was already cleared
        for (item in quotesRepoA.getPendingSyncQueue()) {
            quotesRepoA.deleteSyncQueueItem(item.id)
        }
        assertTrue(quotesRepoA.getPendingSyncQueue().isEmpty())

        val engA = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = libRepoA,
            storage = storageA,
            bookImporter = BookImporter(storageA, libRepoA, quotesRepoA),
            quotesRepository = quotesRepoA,
            quotesDeviceIdOverride = "android-seed-test",
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val first = engA.syncQuotesOnly()
        assertTrue("unexpected errors: ${first.errors}", first.errors.isEmpty())
        assertEquals(1, first.quotesPushed)

        val second = engA.syncQuotesOnly()
        assertTrue("unexpected errors: ${second.errors}", second.errors.isEmpty())
        assertEquals(0, second.quotesPushed)
    }
}
