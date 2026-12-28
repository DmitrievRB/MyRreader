package com.myreader.app.sync.transport

import com.myreader.app.sync.DiscoveryResult
import com.myreader.app.sync.DriveApi
import com.myreader.app.sync.DriveApiException
import com.myreader.app.sync.DriveBreadcrumb
import com.myreader.app.sync.DriveFile
import com.myreader.app.sync.DriveSyncStatus
import com.myreader.app.sync.FolderListing
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.text.Normalizer
import java.util.Locale
import java.util.concurrent.atomic.AtomicInteger

class SyncTransportContractTest {

    @Test
    fun `in-memory transport passes contract suite`() = runTest {
        runContractSuite { InMemoryTransport() }
    }

    @Test
    fun `google drive transport passes contract suite`() = runTest {
        val fake = ContractFakeDriveApi()
        val store = InMemoryProviderIdStore()
        runContractSuite {
            GoogleDriveTransport(
                drive = fake,
                rootIdProvider = { "root-folder" },
                providerIdStore = store,
            )
        }
    }

    @Test
    fun `retrying transport rewinds bodyProvider on put and honors retryAfter`() = runTest {
        val inner = InMemoryTransport()
        val attempts = AtomicInteger(0)
        val recordedDelays = mutableListOf<Long>()
        val flaky = object : SyncTransport by inner {
            override suspend fun put(
                relPath: String,
                size: Long,
                options: PutOptions,
                bodyProvider: () -> InputStream,
            ): RemoteFile {
                // Consume the stream on every attempt so we verify bodyProvider rewinds cleanly.
                val readBytes = bodyProvider().use { it.readBytes() }
                if (attempts.incrementAndGet() <= 2) {
                    throw TransportException.RateLimited(retryAfterMs = 777L, message = "slow down")
                }
                return inner.put(relPath, size, options) { ByteArrayInputStream(readBytes) }
            }
        }
        val retrying = RetryingTransport(
            inner = flaky,
            policy = RetryPolicy(
                maxAttempts = 3,
                baseDelayMs = 10L,
                maxDelayMs = 2_000L,
                jitterMs = 0L,
                sleeper = { recordedDelays.add(it) },
            ),
        )
        val payload = "retry-body-payload-12345".toByteArray(StandardCharsets.UTF_8)
        val providerCalls = AtomicInteger(0)
        val uploaded = retrying.put("retry.txt", payload.size.toLong()) {
            providerCalls.incrementAndGet()
            ByteArrayInputStream(payload)
        }
        assertEquals(payload.size.toLong(), uploaded.size)
        assertEquals(3, providerCalls.get())
        assertEquals(listOf(777L, 777L), recordedDelays)
        assertArrayEquals(payload, retrying.readAllBytes("retry.txt", 1024L).first)
    }

    @Test
    fun `google drive transport picks newest duplicate deterministically and maps errors`() = runTest {
        val fake = ContractFakeDriveApi()
        fake.insertRawFile("root-folder", "dup-old", "Book.fb2", "old".toByteArray(), modMs = 1_000L)
        fake.insertRawFile("root-folder", "dup-new-b", "book.fb2", "new-b".toByteArray(), modMs = 5_000L)
        fake.insertRawFile("root-folder", "dup-new-a", "BOOK.fb2", "new-a".toByteArray(), modMs = 5_000L)

        val transport = GoogleDriveTransport(fake, rootIdProvider = { "root-folder" })
        val list = transport.list("")
        assertEquals(1, list.size)
        assertArrayEquals("new-a".toByteArray(), transport.readAllBytes("book.fb2", 1024L).first)

        val errorCases = listOf(
            DriveApiException(401, "", "unauth") to TransportException.Unauthorized::class,
            DriveApiException(403, "forbidden", "nope") to TransportException.Forbidden::class,
            DriveApiException(403, "storageQuotaExceeded", "full") to TransportException.QuotaExceeded::class,
            DriveApiException(429, "rateLimitExceeded", "too many", retryAfterMs = 2_000L) to TransportException.RateLimited::class,
            DriveApiException(507, "", "disk full") to TransportException.QuotaExceeded::class,
            DriveApiException(409, "", "conflict") to TransportException.Conflict::class,
            IOException("offline") to TransportException.Offline::class,
        )
        for ((thrown, expectedType) in errorCases) {
            fake.nextError = thrown
            val actual = runCatching { transport.ping() }.exceptionOrNull()
            assertTrue("Expected $expectedType for $thrown, got $actual", expectedType.isInstance(actual))
        }
    }

    @Test
    fun `google drive transport recovers from stale cached provider id on open`() = runTest {
        val fake = ContractFakeDriveApi()
        val store = InMemoryProviderIdStore()
        fake.insertRawFile("root-folder", "fresh-id", "stale.txt", "fresh-data".toByteArray(), modMs = 10_000L)
        store.setProviderId(GoogleDriveTransport.LEGACY_TRANSPORT_ID, "stale.txt", "dead-id")

        val transport = GoogleDriveTransport(fake, rootIdProvider = { "root-folder" }, providerIdStore = store)
        val (bytes, _) = transport.readAllBytes("stale.txt", 1024L)
        assertArrayEquals("fresh-data".toByteArray(), bytes)
        assertEquals("fresh-id", store.getProviderId(GoogleDriveTransport.LEGACY_TRANSPORT_ID, "stale.txt"))
    }

    internal suspend fun runContractSuite(factory: () -> SyncTransport) {
        val t = factory()

        // 1. Ping & quota
        val quota = t.ping()
        assertTrue(quota.known)

        // 2. Idempotent nested ensureDir
        t.ensureDir(".myreader_quotes/processed")
        t.ensureDir(".myreader_quotes/processed")

        // 3. Stat missing -> NotFound
        val missing = runCatching { t.stat("missing.txt") }.exceptionOrNull()
        assertTrue(missing is TransportException.NotFound)
        assertFalse(t.exists("missing.txt"))

        // 4. Put create + overwrite without duplicates (NFC cyrillic + spaces)
        val nfdName = Normalizer.normalize("Война и мир — ёжик.txt", Normalizer.Form.NFD)
        val v1 = "version-1".toByteArray(StandardCharsets.UTF_8)
        val v2 = "version-2-longer".toByteArray(StandardCharsets.UTF_8)
        t.putBytes(nfdName, v1)
        val metaV2 = t.putBytes(nfdName, v2)
        assertEquals(v2.size.toLong(), metaV2.size)
        assertArrayEquals(v2, t.readAllBytes(nfdName, 1024L).first)
        val rootItems = t.list("")
        val matching = rootItems.filter { TransportPath.pathKey(it.name) == TransportPath.pathKey(nfdName) }
        assertEquals("Overwrite must not create duplicate entries", 1, matching.size)

        // 5. Large streaming read (> 1 MB)
        val largeData = ByteArray(1_250_000) { (it % 251).toByte() }
        t.putBytes("large.bin", largeData)
        val streamed = t.open("large.bin") { input, meta ->
            assertEquals(largeData.size.toLong(), meta.size)
            input.readBytes()
        }
        assertArrayEquals(largeData, streamed)

        // 6. Move into subfolder + overwrite existing destination
        val dstPath = ".myreader_quotes/processed/packet.json"
        t.putBytes(".myreader_quotes/packet.json", "{\"v\":1}".toByteArray())
        t.putBytes(dstPath, "{\"v\":0}".toByteArray())
        t.move(".myreader_quotes/packet.json", dstPath)
        assertFalse(t.exists(".myreader_quotes/packet.json"))
        assertEquals("{\"v\":1}", String(t.readAllBytes(dstPath, 1024L).first, StandardCharsets.UTF_8))

        // 7. Conditional write check when supported
        if (t.capabilities.conditionalWrite) {
            val fresh = t.putBytes("etag.txt", "a".toByteArray())
            t.putBytes("etag.txt", "b".toByteArray(), PutOptions(ifMatchETag = fresh.etag))
            val conflict = runCatching {
                t.putBytes("etag.txt", "c".toByteArray(), PutOptions(ifMatchETag = fresh.etag))
            }.exceptionOrNull()
            assertTrue(conflict is TransportException.Conflict)
        }

        // 8. Idempotent delete
        t.delete("large.bin")
        t.delete("large.bin")
        assertFalse(t.exists("large.bin"))

        // 9. Path validation
        for (bad in listOf("../x", "a\\b", "/abs", "C:/x")) {
            val err = runCatching { t.stat(bad) }.exceptionOrNull()
            assertTrue("Expected InvalidPath for $bad, got $err", err is TransportException.InvalidPath)
        }
    }

    private class InMemoryProviderIdStore : ProviderIdStore {
        private val map = linkedMapOf<Pair<String, String>, String>()
        override suspend fun getProviderId(transportId: String, relPath: String): String? =
            map[transportId to relPath]
        override suspend fun setProviderId(transportId: String, relPath: String, providerId: String) {
            map[transportId to relPath] = providerId
        }
        override suspend fun deleteProviderId(transportId: String, relPath: String) {
            map.remove(transportId to relPath)
        }
    }

    private class ContractFakeDriveApi : DriveApi {
        private data class Node(
            var id: String,
            var name: String,
            var parentId: String,
            var isFolder: Boolean,
            var content: ByteArray = ByteArray(0),
            var modifiedMs: Long = 1_000L,
        )

        private val nodes = linkedMapOf<String, Node>(
            "root-folder" to Node("root-folder", "Books", "", true)
        )
        private var seq = 1
        var nextError: Throwable? = null

        fun insertRawFile(parentId: String, id: String, name: String, bytes: ByteArray, modMs: Long) {
            nodes[id] = Node(id, name, parentId, false, bytes.copyOf(), modMs)
        }

        private fun maybeThrow() {
            val err = nextError ?: return
            nextError = null
            throw err
        }

        override fun status(): DriveSyncStatus = DriveSyncStatus(
            connected = true,
            booksFolderId = "root-folder",
        )

        override suspend fun ensureValidToken(): String = "tok"

        override suspend fun getStorageQuota(): TransportQuota {
            maybeThrow()
            val used = nodes.values.filter { !it.isFolder }.sumOf { it.content.size.toLong() }
            return TransportQuota(usedBytes = used, totalBytes = 10_000_000L, known = true)
        }

        override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> {
            maybeThrow()
            return nodes.values
                .filter { it.parentId == folderId && (!onlyFolders || it.isFolder) }
                .map { it.toDriveFile() }
        }

        override suspend fun getFile(fileId: String): DriveFile {
            maybeThrow()
            return (nodes[fileId] ?: throw DriveApiException(404, "notFound", "not found")).toDriveFile()
        }

        override suspend fun browseFolder(folderId: String): FolderListing {
            val cur = getFile(folderId)
            return FolderListing(cur, listOf(DriveBreadcrumb(cur.id, cur.name)), emptyList(), emptyList())
        }

        override suspend fun createFolder(parentId: String, name: String): DriveFile {
            maybeThrow()
            val id = "dir-${seq++}"
            val node = Node(id, name, parentId, true, modifiedMs = System.currentTimeMillis())
            nodes[id] = node
            return node.toDriveFile()
        }

        override suspend fun discoverFolders(): DiscoveryResult = DiscoveryResult()

        override suspend fun downloadBytes(fileId: String, maxBytes: Long): ByteArray {
            maybeThrow()
            val node = nodes[fileId] ?: throw DriveApiException(404, "notFound", "not found")
            return node.content.copyOf()
        }

        override suspend fun <T> openFileStream(fileId: String, reader: suspend (InputStream) -> T): T {
            maybeThrow()
            val node = nodes[fileId] ?: throw DriveApiException(404, "notFound", "not found")
            return ByteArrayInputStream(node.content.copyOf()).use { reader(it) }
        }

        override suspend fun downloadFileToPath(fileId: String, destFile: File) {
            destFile.writeBytes(downloadBytes(fileId, Long.MAX_VALUE))
        }

        override suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray): DriveFile {
            maybeThrow()
            val id = "file-${seq++}"
            val node = Node(id, name, parentId, false, bytes.copyOf(), System.currentTimeMillis())
            nodes[id] = node
            return node.toDriveFile()
        }

        override suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String): DriveFile =
            uploadNewFile(parentId, remoteName, mimeType, localFile.readBytes())

        override suspend fun updateFileContent(fileId: String, newName: String?, mimeType: String, bytes: ByteArray): DriveFile {
            maybeThrow()
            val node = nodes[fileId] ?: throw DriveApiException(404, "notFound", "not found")
            if (!newName.isNullOrBlank()) node.name = newName
            node.content = bytes.copyOf()
            node.modifiedMs = System.currentTimeMillis()
            return node.toDriveFile()
        }

        override suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String?): DriveFile {
            maybeThrow()
            val node = nodes[fileId] ?: throw DriveApiException(404, "notFound", "not found")
            if (addParentId.isNotBlank()) node.parentId = addParentId
            if (!newName.isNullOrBlank()) node.name = newName
            node.modifiedMs = System.currentTimeMillis()
            return node.toDriveFile()
        }

        override suspend fun deleteFile(fileId: String) {
            maybeThrow()
            nodes.remove(fileId)
        }

        private fun Node.toDriveFile(): DriveFile = DriveFile(
            id = id,
            name = name,
            size = content.size.toLong(),
            md5Checksum = if (isFolder) "" else md5Hex(content),
            modifiedMs = modifiedMs,
            parents = if (parentId.isEmpty()) emptyList() else listOf(parentId),
            isFolder = isFolder,
        )

        private fun md5Hex(bytes: ByteArray): String =
            MessageDigest.getInstance("MD5").digest(bytes)
                .joinToString("") { String.format(Locale.ROOT, "%02x", it) }
    }
}
