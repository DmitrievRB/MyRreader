package com.myreader.app.sync

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.sync.transport.GoogleDriveTransport
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.BufferedReader
import java.io.File
import java.io.IOException
import java.io.InputStreamReader
import java.net.InetAddress
import java.net.ServerSocket
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

private class NetworkToggleDriveApi : DriveApi {
    var statusState = DriveSyncStatus(
        hasCredentials = true,
        connected = true,
        booksFolderId = "books-root",
    )
    val folders = linkedMapOf<String, MutableList<DriveFile>>()
    val contents = linkedMapOf<String, ByteArray>()
    var failNetwork = false

    override fun status(): DriveSyncStatus = statusState

    override suspend fun ensureValidToken(): String {
        if (failNetwork) throw IOException("network unreachable")
        return "fake-token"
    }

    override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> {
        if (failNetwork) throw IOException("network unreachable")
        val list = folders[folderId].orEmpty()
        return if (onlyFolders) list.filter { it.isFolder } else list.toList()
    }

    override suspend fun getFile(fileId: String): DriveFile {
        if (failNetwork) throw IOException("network unreachable")
        return folders.values.flatten().firstOrNull { it.id == fileId }
            ?: DriveFile(id = fileId, name = "$fileId.fb2")
    }

    override suspend fun browseFolder(folderId: String): FolderListing {
        if (failNetwork) throw IOException("network unreachable")
        val cur = DriveFile(id = folderId, name = folderId, isFolder = true)
        val children = listChildren(folderId)
        return FolderListing(cur, emptyList(), children.filter { it.isFolder }, children.filter { !it.isFolder })
    }

    override suspend fun createFolder(parentId: String, name: String): DriveFile {
        if (failNetwork) throw IOException("network unreachable")
        val f = DriveFile(id = "fld-$name", name = name, isFolder = true, parents = listOf(parentId))
        folders.getOrPut(parentId) { mutableListOf() }.add(f)
        return f
    }

    override suspend fun discoverFolders(): DiscoveryResult = DiscoveryResult()

    override suspend fun downloadBytes(fileId: String, maxBytes: Long): ByteArray {
        if (failNetwork) throw IOException("network unreachable")
        return contents[fileId]?.copyOf() ?: error("not found: $fileId")
    }

    override suspend fun downloadFileToPath(fileId: String, destFile: File) {
        if (failNetwork) throw IOException("network unreachable")
        val data = contents[fileId] ?: error("not found: $fileId")
        destFile.parentFile?.mkdirs()
        destFile.writeBytes(data)
    }

    override suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray): DriveFile {
        if (failNetwork) throw IOException("network unreachable")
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
        if (failNetwork) throw IOException("network unreachable")
        contents[fileId] = bytes.copyOf()
        return DriveFile(id = fileId, name = newName ?: fileId, size = bytes.size.toLong(), md5Checksum = md5Hex(bytes))
    }

    override suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String?): DriveFile {
        if (failNetwork) throw IOException("network unreachable")
        var target: DriveFile? = null
        folders.values.forEach { list ->
            val idx = list.indexOfFirst { it.id == fileId }
            if (idx >= 0) target = list.removeAt(idx)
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
        if (failNetwork) throw IOException("network unreachable")
        contents.remove(fileId)
        folders.values.forEach { list -> list.removeAll { it.id == fileId } }
    }

    private fun md5Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("MD5").digest(bytes)
        return digest.joinToString("") { "%02x".format(it) }
    }
}

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class SyncEdgeCasesTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository
    private lateinit var storage: AppStorage
    private lateinit var importer: BookImporter

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LibraryRepository(db)
        storage = AppStorage(
            rootDir = File(tempFolder.root, "files"),
            cacheRootDir = File(tempFolder.root, "cache"),
        ).apply { ensureDirectories() }
        importer = BookImporter(storage, repo)
    }

    @After
    fun tearDown() {
        db.close()
    }

    private fun writeSampleFb2(name: String): File {
        val file = File(tempFolder.root, name)
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
              <description><title-info>
                <author><first-name>Антон</first-name><last-name>Чехов</last-name></author>
                <book-title>Палата №6</book-title>
              </title-info></description>
              <body>
                <section><title><p>Глава 1</p></title><p>В больничном дворе стоит небольшой флигель.</p></section>
              </body>
            </FictionBook>
        """.trimIndent()
        file.writeText(xml, StandardCharsets.UTF_8)
        return file
    }

    @Test
    fun `offline queue enqueues on network failure and flushes when network recovers`() = runTest {
        val drive = NetworkToggleDriveApi()
        val engine = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = repo,
            storage = storage,
            bookImporter = importer,
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val bookId = importer.importDownloadedBook(writeSampleFb2("palata6.fb2"), "palata6.fb2")
        repo.updateReadingProgress(
            bookId = bookId,
            chapterIdx = 0,
            charOffset = 25,
            selector = TextQuoteSelector(anchor = "небольшой флигель"),
            progressPercent = 42.0,
            recordHistory = false,
        )

        drive.failNetwork = true
        val okWhileOffline = engine.syncBookOnClose(bookId)
        assertFalse(okWhileOffline)

        val pending = repo.getPendingSyncQueue()
        assertTrue(pending.any { it.action == "push_po" && it.bookId == bookId })

        drive.failNetwork = false
        val summary = engine.syncAll("background")
        assertTrue(summary.queueFlushed >= 1)
        assertEquals(0, summary.queueRemaining)

        val posFolder = drive.folders["books-root"].orEmpty().first { it.name == SyncEngine.POSITIONS_SUBFOLDER_NAME }
        val poFiles = drive.folders[posFolder.id].orEmpty().filter { it.name.endsWith(".po") }
        assertEquals(1, poFiles.size)
        val parsedPo = MoonPoCodec.parsePo(drive.contents[poFiles.first().id]!!)
        assertEquals(42.0, parsedPo.percent, 0.2)
    }

    @Test
    fun `sync restores missing local file for existing db record without duplicates`() = runTest {
        val drive = NetworkToggleDriveApi()
        val engine = SyncEngine(
            transport = GoogleDriveTransport(drive, { drive.status().booksFolderId }),
            repository = repo,
            storage = storage,
            bookImporter = importer,
            isConnected = { drive.status().connected },
            hasBooksRoot = { drive.status().booksFolderId.isNotBlank() },
        )

        val sampleFile = writeSampleFb2("palata6.fb2")
        val originalBookId = importer.importDownloadedBook(sampleFile, "palata6.fb2")
        val originalBook = repo.getBookById(originalBookId)!!
        val bytes = File(originalBook.filePath).readBytes()
        val uploadedRemote = drive.uploadNewFile("books-root", "palata6.fb2", "application/x-fictionbook+xml", bytes)
        repo.updateBookDriveFileId(originalBookId, uploadedRemote.id)
        repo.updateReadingProgress(
            bookId = originalBookId,
            chapterIdx = 0,
            charOffset = 15,
            selector = TextQuoteSelector(anchor = "небольшой флигель"),
            progressPercent = 33.0,
            recordHistory = false,
        )

        // Simulate wiped Books/MyReader/ folder while DB record remains.
        assertTrue(File(originalBook.filePath).delete())
        assertFalse(File(originalBook.filePath).exists())

        val summary = engine.syncAll("manual")
        assertEquals(1, summary.downloaded)

        val allBooks = repo.getAllBooks()
        assertEquals(1, allBooks.size)
        val restored = allBooks.first()
        assertEquals(originalBookId, restored.id)
        assertEquals(33.0, restored.progressPercent, 0.2)
        val restoredFile = File(restored.filePath)
        assertTrue("expected restored file to exist", restoredFile.isFile && restoredFile.length() > 0L)
    }

    @Test
    fun `http client auto-refreshes expired token on 401 and marks needsReconnect on invalid_grant`() = runTest {
        val fileCalls = AtomicInteger(0)
        val returnInvalidGrant = AtomicBoolean(false)
        val running = AtomicBoolean(true)
        val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))

        val serverThread = Thread {
            while (running.get()) {
                val socket = runCatching { server.accept() }.getOrNull() ?: break
                runCatching {
                    socket.use { s ->
                        val reader = BufferedReader(InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8))
                        val requestLine = reader.readLine() ?: return@use
                        val path = requestLine.split(" ").getOrNull(1).orEmpty()
                        var authHeader = ""
                        var contentLength = 0
                        while (true) {
                            val line = reader.readLine() ?: break
                            if (line.isEmpty()) break
                            val idx = line.indexOf(':')
                            if (idx > 0) {
                                val name = line.substring(0, idx).trim()
                                val value = line.substring(idx + 1).trim()
                                if (name.equals("Authorization", ignoreCase = true)) {
                                    authHeader = value
                                } else if (name.equals("Content-Length", ignoreCase = true)) {
                                    contentLength = value.toIntOrNull() ?: 0
                                }
                            }
                        }
                        if (contentLength > 0) {
                            val buf = CharArray(contentLength)
                            var read = 0
                            while (read < contentLength) {
                                val r = reader.read(buf, read, contentLength - read)
                                if (r <= 0) break
                                read += r
                            }
                        }

                        val (statusLine, body) = when {
                            path.startsWith("/drive/v3/files/file-123") -> {
                                val attempt = fileCalls.incrementAndGet()
                                if (attempt == 1 && authHeader == "Bearer stale-access") {
                                    "HTTP/1.1 401 Unauthorized" to """{"error":{"code":401,"message":"Invalid Credentials"}}"""
                                } else if (authHeader == "Bearer fresh-access") {
                                    "HTTP/1.1 200 OK" to """{"id":"file-123","name":"test.fb2","mimeType":"application/octet-stream","size":"120"}"""
                                } else {
                                    "HTTP/1.1 401 Unauthorized" to """{"error":{"code":401,"message":"Unexpected token"}}"""
                                }
                            }
                            path.startsWith("/token") -> {
                                if (returnInvalidGrant.get()) {
                                    "HTTP/1.1 400 Bad Request" to """{"error":"invalid_grant","error_description":"Token has been expired or revoked."}"""
                                } else {
                                    "HTTP/1.1 200 OK" to """{"access_token":"fresh-access","expires_in":3600,"token_type":"Bearer"}"""
                                }
                            }
                            else -> "HTTP/1.1 404 Not Found" to """{"error":"not_found"}"""
                        }

                        val bodyBytes = body.toByteArray(StandardCharsets.UTF_8)
                        val headers = "$statusLine\r\nContent-Type: application/json\r\nContent-Length: ${bodyBytes.size}\r\nConnection: close\r\n\r\n"
                        s.getOutputStream().apply {
                            write(headers.toByteArray(StandardCharsets.UTF_8))
                            write(bodyBytes)
                            flush()
                        }
                    }
                }
            }
        }
        serverThread.isDaemon = true
        serverThread.start()

        try {
            val baseUrl = "http://127.0.0.1:${server.localPort}"
            val store = DriveCredentialStore(storage)
            store.saveCredentials("client-id", "client-secret")
            store.saveToken(
                DriveToken(
                    accessToken = "stale-access",
                    refreshToken = "refresh-1",
                    expiryUnixMs = System.currentTimeMillis() + 300_000L,
                )
            )

            val client = HttpGoogleDriveClient(
                store = store,
                storage = storage,
                openBrowser = {},
                options = DriveEndpointOptions(
                    tokenUrl = "$baseUrl/token",
                    apiBaseUrl = "$baseUrl/drive/v3",
                    uploadBaseUrl = "$baseUrl/upload/drive/v3",
                ),
            )

            val file = client.getFile("file-123")
            assertEquals("file-123", file.id)
            assertEquals("test.fb2", file.name)
            assertEquals("fresh-access", store.getToken()?.accessToken)

            returnInvalidGrant.set(true)
            store.saveToken(
                DriveToken(
                    accessToken = "expired-access",
                    refreshToken = "revoked-refresh",
                    expiryUnixMs = 1_000L,
                )
            )
            var threwNeedsReconnect = false
            try {
                client.ensureValidToken()
            } catch (_: DriveNeedsReconnectException) {
                threwNeedsReconnect = true
            }
            assertTrue(threwNeedsReconnect)
            assertTrue(store.getConfig().needsReconnect)
        } finally {
            running.set(false)
            runCatching { server.close() }
        }
    }

    @Test
    fun `legacy poFileId does not block pushing po on another transport`() = runTest {
        val drive = NetworkToggleDriveApi()
        val yandexTransport = GoogleDriveTransport(
            drive = drive,
            rootIdProvider = { drive.status().booksFolderId },
            id = com.myreader.app.sync.transport.SyncProfileStore.TRANSPORT_YANDEX,
            displayName = "Яндекс Диск",
        )
        val engine = SyncEngine(
            transport = yandexTransport,
            repository = repo,
            storage = storage,
            bookImporter = importer,
            isConnected = { true },
            hasBooksRoot = { true },
            remoteStateStore = com.myreader.app.sync.transport.RemoteStateStore(db.remoteStateDao()),
        )

        val bookId = importer.importDownloadedBook(writeSampleFb2("tango.fb2"), "tango.fb2")
        val book = repo.getBookById(bookId)!!
        drive.uploadNewFile("books-root", "tango.fb2", "application/x-fictionbook+xml", File(book.filePath).readBytes())

        // Simulate stale poFileId left over from legacy Google Drive sync.
        val nowMs = System.currentTimeMillis()
        repo.applySyncedProgress(
            bookId = bookId,
            chapterIdx = 0,
            charOffset = 20,
            selector = TextQuoteSelector(),
            progressPercent = 15.0,
            syncTimestampMs = nowMs,
            poFileId = "legacy-gdrive-po-id",
            poSplitIdx = 0,
            historySource = "test",
        )

        val summary = engine.syncAll("manual")
        assertEquals(1, summary.positionsPushed)
        val posFolder = drive.folders["books-root"].orEmpty().first { it.name == SyncEngine.POSITIONS_SUBFOLDER_NAME }
        val poFiles = drive.folders[posFolder.id].orEmpty().filter { it.name.endsWith(".po") }
        assertEquals(1, poFiles.size)
        assertEquals("tango.fb2.po", poFiles.first().name)
    }

    @Test
    fun `re-read book after deleted remote po pushes fresh po`() = runTest {
        val drive = NetworkToggleDriveApi()
        val remoteState = com.myreader.app.sync.transport.RemoteStateStore(db.remoteStateDao())
        val yandexTransport = GoogleDriveTransport(
            drive = drive,
            rootIdProvider = { drive.status().booksFolderId },
            id = com.myreader.app.sync.transport.SyncProfileStore.TRANSPORT_YANDEX,
            displayName = "Яндекс Диск",
        )
        val engine = SyncEngine(
            transport = yandexTransport,
            repository = repo,
            storage = storage,
            bookImporter = importer,
            isConnected = { true },
            hasBooksRoot = { true },
            remoteStateStore = remoteState,
        )

        val t1Sec = 1_700_000_000L
        val t1Ms = t1Sec * 1000L
        val t2Ms = t1Ms + 10_000L

        val bookAId = importer.importDownloadedBook(writeSampleFb2("book_a.fb2"), "book_a.fb2")
        val bookA = repo.getBookById(bookAId)!!
        drive.uploadNewFile("books-root", "book_a.fb2", "application/x-fictionbook+xml", File(bookA.filePath).readBytes())
        repo.applySyncedProgress(
            bookId = bookAId,
            chapterIdx = 0,
            charOffset = 30,
            selector = TextQuoteSelector(),
            progressPercent = 25.0,
            syncTimestampMs = t2Ms,
            poFileId = "",
            poSplitIdx = 0,
            historySource = "test",
        )

        val bookBId = importer.importDownloadedBook(writeSampleFb2("book_b.fb2"), "book_b.fb2")
        val bookB = repo.getBookById(bookBId)!!
        drive.uploadNewFile("books-root", "book_b.fb2", "application/x-fictionbook+xml", File(bookB.filePath).readBytes())
        val posFolder = drive.createFolder("books-root", SyncEngine.POSITIONS_SUBFOLDER_NAME)
        drive.uploadNewFile(
            posFolder.id,
            "book_b.fb2.po",
            SyncEngine.PO_MIME_TYPE,
            MoonPoCodec.formatPo(MoonPoCodec.PoPosition(t1Ms + 3_000L, 0, 0, 10, 5.0)),
        )

        // Simulate old synced_at record for book_a's deleted .po at t1Sec.
        db.remoteStateDao().upsert(
            com.myreader.app.data.db.RemoteStateEntity(
                transportId = com.myreader.app.sync.transport.SyncProfileStore.TRANSPORT_YANDEX,
                path = "${SyncEngine.POSITIONS_SUBFOLDER_NAME}/book_a.fb2.po",
                syncedAt = t1Sec,
            )
        )

        val summary = engine.syncAll("manual")
        assertEquals(1, summary.positionsPushed)
        val poFiles = drive.folders[posFolder.id].orEmpty().filter { it.name.endsWith(".po") }
        assertEquals(1, poFiles.size)
        assertEquals("book_a.fb2.po", poFiles.first().name)
    }

    @Test
    fun `scanBooksDirectory ignores hidden and trashed files`() = runTest {
        writeSampleFb2("real.fb2").copyTo(File(storage.booksDir, "real.fb2"), overwrite = true)
        writeSampleFb2("trashed.fb2").copyTo(File(storage.booksDir, ".trashed-1800523348-trashed.fb2"), overwrite = true)
        val added = importer.scanBooksDirectory()
        assertEquals(1, added)
        assertEquals(listOf("real.fb2"), repo.getAllBooks().map { it.filename })
    }
}
