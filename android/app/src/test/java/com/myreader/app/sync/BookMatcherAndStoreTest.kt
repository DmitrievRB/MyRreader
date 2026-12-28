package com.myreader.app.sync

import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.reader.PositionPayload
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class BookMatcherAndStoreTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun reconcileBooksThreePassAndConflictDetection() {
        val local = listOf(
            BookEntity(id = 1, title = "Book 1", format = "fb2", filePath = "/b1.fb2", filename = "b1.fb2", fileMd5 = "aaa", driveFileId = "drv-1", addedAt = 1L),
            BookEntity(id = 2, title = "Book 2", format = "fb2", filePath = "/b2.fb2", filename = "b2.fb2", fileMd5 = "bbb", addedAt = 1L),
            BookEntity(id = 3, title = "Book 3", format = "fb2", filePath = "/b3.fb2", filename = "same.fb2", fileMd5 = "ccc", addedAt = 1L),
            BookEntity(id = 4, title = "Book 4", format = "fb2", filePath = "/b4.fb2", filename = "local_only.fb2", fileMd5 = "ddd", addedAt = 1L),
        )
        val remote = listOf(
            DriveFile(id = "drv-1", name = "b1_renamed.fb2", md5Checksum = "aaa"),
            DriveFile(id = "drv-2", name = "renamed_on_drive.fb2.zip", md5Checksum = "bbb"),
            DriveFile(id = "drv-3", name = "SAME.FB2", md5Checksum = "different_md5"),
            DriveFile(id = "drv-4", name = "cloud_only.fb2.zip", md5Checksum = "eee"),
            DriveFile(id = "drv-folder", name = "Sub", isFolder = true),
        )

        val matches = BookMatcher.reconcileBooks(local, remote)
        val byLocal = matches.filter { it.localBookId > 0 }.associateBy { it.localBookId }

        assertEquals(BookMatcher.MatchKind.DRIVE_ID, byLocal[1]?.matchedBy)
        assertEquals(BookMatcher.MatchKind.MD5, byLocal[2]?.matchedBy)
        assertTrue(byLocal[2]?.needsLink == true)
        assertEquals("drv-2", byLocal[2]?.remoteFile?.id)
        assertEquals(BookMatcher.MatchKind.FILENAME_CONFLICT, byLocal[3]?.matchedBy)
        assertTrue(byLocal[3]?.contentChanged == true)
        assertEquals(BookMatcher.MatchKind.LOCAL_ONLY, byLocal[4]?.matchedBy)

        val remoteOnly = matches.filter { it.matchedBy == BookMatcher.MatchKind.REMOTE_ONLY }
        assertEquals(1, remoteOnly.size)
        assertEquals("drv-4", remoteOnly.first().remoteFile?.id)
    }

    @Test
    fun oauthCredentialsParserHandlesInstalledWebAndServiceAccount() {
        val desktopJson = """{"installed":{"client_id":"123.apps.googleusercontent.com","client_secret":"sec-456"}}"""
        val parsed = OAuthCredentialsParser.parse(desktopJson)
        assertEquals("123.apps.googleusercontent.com", parsed.clientId)
        assertEquals("sec-456", parsed.clientSecret)

        val webJson = """{"web":{"client_id":"web.apps.googleusercontent.com"}}"""
        assertTrue(runCatching { OAuthCredentialsParser.parse(webJson) }.isFailure)

        val saJson = """{"type":"service_account","client_email":"a@b.iam"}"""
        assertTrue(runCatching { OAuthCredentialsParser.parse(saJson) }.isFailure)
    }

    @Test
    fun credentialStorePersistsAndRestoresWithCipher() {
        val root = tempFolder.newFolder("root")
        val cache = tempFolder.newFolder("cache")
        val storage = AppStorage(root, cache).apply { ensureDirectories() }

        val xorCipher = object : SecretCipher {
            override fun encrypt(plain: ByteArray): ByteArray = plain.map { (it.toInt() xor 0x5A).toByte() }.toByteArray()
            override fun decrypt(cipherText: ByteArray): ByteArray = cipherText.map { (it.toInt() xor 0x5A).toByte() }.toByteArray()
        }

        val store = DriveCredentialStore(storage, cipher = xorCipher)
        store.saveCredentials("cid-1", "sec-1")
        store.saveToken(DriveToken(accessToken = "acc-1", refreshToken = "ref-1", expiryUnixMs = 9_999_999_999_999L))
        store.updateAccountInfo("Иван", "ivan@example.com")
        store.setFolders("b1", "Books", "Мой Диск / Books")

        val reloaded = DriveCredentialStore(storage, cipher = xorCipher)
        val st = reloaded.status()
        assertTrue(st.connected)
        assertEquals("cid-1", st.clientId)
        assertEquals("ivan@example.com", st.accountEmail)
        assertEquals("b1", st.booksFolderId)

        reloaded.markNeedsReconnect("token expired")
        assertFalse(reloaded.status().connected)
        assertTrue(reloaded.status().needsReconnect)

        reloaded.clearSession()
        assertFalse(reloaded.status().needsReconnect)
        assertFalse(reloaded.status().hasRefreshToken)
    }

    @Test
    fun flexibleTextQuoteSelectorAcceptsBothStringAndObject() {
        val json = Json { ignoreUnknownKeys = true }

        val asStringPayload = """
            {
              "chapterIdx": 2,
              "charOffset": 140,
              "textAnchor": "{\"prefix\":\"before \",\"anchor\":\"target phrase\",\"suffix\":\" after\"}",
              "progressPercent": 33.5
            }
        """.trimIndent()
        val p1 = json.decodeFromString(PositionPayload.serializer(), asStringPayload)
        assertEquals("before ", p1.textAnchor.prefix)
        assertEquals("target phrase", p1.textAnchor.anchor)
        assertEquals(" after", p1.textAnchor.suffix)

        val asObjectPayload = """
            {
              "chapterIdx": 2,
              "charOffset": 140,
              "textAnchor": {"prefix":"p","anchor":"a","suffix":"s"},
              "progressPercent": 33.5
            }
        """.trimIndent()
        val p2 = json.decodeFromString(PositionPayload.serializer(), asObjectPayload)
        assertEquals("p", p2.textAnchor.prefix)
        assertEquals("a", p2.textAnchor.anchor)
        assertEquals("s", p2.textAnchor.suffix)
    }

    @Test
    fun portableCipherAndCredentialStoreSurviveReinstall() {
        val root = tempFolder.newFolder("shared_books_root")
        val cache = tempFolder.newFolder("cache")
        val storage1 = AppStorage(root, cache)
        val store1 = DriveCredentialStore(storage1)
        store1.saveCredentials("client-id-123", "secret-xyz")
        store1.saveToken(
            DriveToken(
                accessToken = "acc-token",
                refreshToken = "ref-token",
                expiryUnixMs = 9_999_999L,
            )
        )
        store1.updateAccountInfo("Reader", "reader@example.com")
        store1.setFolders("b1", "Books", "/Books")

        // Simulate fresh app install reading the same shared directory
        val storage2 = AppStorage(root, tempFolder.newFolder("cache2"))
        val store2 = DriveCredentialStore(storage2)
        val status = store2.reloadFromDisk()
        assertTrue(status.connected)
        assertEquals("client-id-123", status.clientId)
        assertTrue(status.hasClientSecret)
        assertEquals("reader@example.com", status.accountEmail)
        assertEquals("b1", status.booksFolderId)
        assertEquals("ref-token", store2.getToken()?.refreshToken)
    }

    @Test
    fun bookMatcherAndScannerIgnoreHiddenAndTrashedFiles() {
        assertFalse(BookMatcher.isSupportedDriveBookFile(".trashed-1800523348-Book.fb2.zip"))
        assertFalse(BookMatcher.isAndroidImportableBookFile(".trashed-1800523348-Book.fb2.zip"))
        assertFalse(BookMatcher.isSupportedDriveBookFile(".hidden.fb2"))
        assertFalse(BookMatcher.isAndroidImportableBookFile(".hidden.fb2"))
        assertFalse(BookMatcher.isSupportedDriveBookFile("   "))
        assertTrue(BookMatcher.isSupportedDriveBookFile("Book.fb2.zip"))
        assertTrue(BookMatcher.isSupportedDriveBookFile("Book.epub"))
        assertTrue(BookMatcher.isAndroidImportableBookFile("Book.fb2.zip"))
        assertTrue(BookMatcher.isAndroidImportableBookFile("Book.epub"))

        val remote = listOf(
            DriveFile(id = "t1", name = ".trashed-1800523348-Book.fb2.zip", md5Checksum = "aaa"),
            DriveFile(id = "ok1", name = "Book.fb2.zip", md5Checksum = "aaa"),
        )
        val matches = BookMatcher.reconcileBooks(emptyList(), remote)
        assertEquals(1, matches.size)
        assertEquals("ok1", matches.first().remoteFile?.id)
    }
}
