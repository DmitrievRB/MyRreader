package com.myreader.app.sync

import android.app.Application
import android.content.Intent
import android.content.IntentSender
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportQuota
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class GoogleDriveAuthGisTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private class FakeGisClient : GoogleDriveGisClient {
        var nextAuthorize: GisAuthorizationOutcome = GisAuthorizationOutcome.AccessToken("tok-1")
        var intentToken: String? = "tok-intent"
        val clearedTokens = mutableListOf<String>()
        val revokedAccounts = mutableListOf<String?>()
        val seenScopes = mutableListOf<List<String>>()

        override suspend fun authorize(scopes: List<String>, accountEmail: String?): GisAuthorizationOutcome {
            seenScopes.add(scopes)
            return nextAuthorize
        }

        override fun parseResultFromIntent(data: Intent?): String? = intentToken

        override suspend fun clearToken(token: String) {
            clearedTokens.add(token)
        }

        override suspend fun revokeAccess(scopes: List<String>, accountEmail: String?) {
            revokedAccounts.add(accountEmail)
        }
    }

    private fun newStore(): SyncCredentialStore {
        val root = tempFolder.newFolder("app_data")
        val cache = tempFolder.newFolder("app_cache")
        val storage = AppStorage(rootDir = root, cacheRootDir = cache).apply { ensureDirectories() }
        return SyncCredentialStore(storage = storage)
    }

    @Test
    fun `missing GMS triggers friendly GmsUnavailableException and Unauthorized in background`() = runTest {
        val store = newStore()
        val fakeGis = FakeGisClient()
        val auth = GoogleDriveAuthGis(
            credentialStore = store,
            gmsChecker = { false },
            gisClient = fakeGis,
        )

        assertFalse(auth.isPlayServicesAvailable())
        assertFalse(auth.status().hasCredentials)

        var threwGms = false
        try {
            auth.authorizeInteractive()
        } catch (_: GmsUnavailableException) {
            threwGms = true
        }
        assertTrue(threwGms)

        var threwUnauth = false
        try {
            auth.ensureValidToken()
        } catch (_: TransportException.Unauthorized) {
            threwUnauth = true
        }
        assertTrue(threwUnauth)
    }

    @Test
    fun `silent authorize requests drive_file scope and caches token`() = runTest {
        val store = newStore()
        val fakeGis = FakeGisClient()
        val auth = GoogleDriveAuthGis(
            credentialStore = store,
            gmsChecker = { true },
            gisClient = fakeGis,
        )

        val outcome = auth.authorizeInteractive()
        assertTrue(outcome is GisAuthorizationOutcome.AccessToken)
        assertEquals("tok-1", (outcome as GisAuthorizationOutcome.AccessToken).token)
        assertEquals(listOf(listOf(GoogleDriveAuthGis.DRIVE_FILE_SCOPE)), fakeGis.seenScopes)
        assertTrue(auth.status().connected)
        assertEquals("tok-1", auth.ensureValidToken())
    }

    @Test
    fun `background resolution required turns into Unauthorized and marks needsReconnect`() = runTest {
        val store = newStore()
        val fakeGis = FakeGisClient()
        val auth = GoogleDriveAuthGis(
            credentialStore = store,
            gmsChecker = { true },
            gisClient = fakeGis,
        )

        // First mark session connected without cached token (simulating cold background SyncWorker start).
        store.setSecret(
            GoogleDriveAuthGis.SECRET_KEY,
            """{"connected":true,"accountEmail":"user@example.com"}""",
        )
        auth.reloadFromDisk()

        val ctx = RuntimeEnvironment.getApplication()
        val sender: IntentSender = android.app.PendingIntent.getActivity(
            ctx,
            0,
            Intent("android.intent.action.VIEW"),
            android.app.PendingIntent.FLAG_IMMUTABLE,
        ).intentSender
        fakeGis.nextAuthorize = GisAuthorizationOutcome.ResolutionRequired(sender)

        var threwUnauth = false
        try {
            auth.ensureValidToken()
        } catch (_: TransportException.Unauthorized) {
            threwUnauth = true
        }
        assertTrue(threwUnauth)
        assertTrue(auth.status().needsReconnect)
    }

    @Test
    fun `clearAndReauthorize clears stale token and fetches fresh token`() = runTest {
        val store = newStore()
        val fakeGis = FakeGisClient().apply {
            nextAuthorize = GisAuthorizationOutcome.AccessToken("tok-old")
        }
        val auth = GoogleDriveAuthGis(
            credentialStore = store,
            gmsChecker = { true },
            gisClient = fakeGis,
        )
        auth.authorizeInteractive()

        fakeGis.nextAuthorize = GisAuthorizationOutcome.AccessToken("tok-new")
        val fresh = auth.clearAndReauthorize("tok-old")
        assertEquals("tok-new", fresh)
        assertEquals(listOf("tok-old"), fakeGis.clearedTokens)
    }

    @Test
    fun `disconnect revokes access and preserves gdrive_legacy secret`() = runTest {
        val store = newStore()
        store.setSecret(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY, """{"refresh_token":"legacy-keep"}""")
        val fakeGis = FakeGisClient()
        val auth = GoogleDriveAuthGis(
            credentialStore = store,
            gmsChecker = { true },
            gisClient = fakeGis,
        )
        auth.authorizeInteractive()
        auth.updateAccountInfo("Reader", "reader@example.com")

        val st = auth.disconnect()
        assertFalse(st.connected)
        assertEquals(listOf<String?>("reader@example.com"), fakeGis.revokedAccounts)
        assertEquals("""{"refresh_token":"legacy-keep"}""", store.getSecret(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY))
    }

    @Test
    fun `ensureAppRootBooksFolder creates MyReader_Books idempotently`() = runTest {
        val created = mutableListOf<DriveFile>()
        var seq = 0
        val fakeDrive = object : DriveApi {
            override fun status() = DriveSyncStatus()
            override suspend fun ensureValidToken() = "tok"
            override suspend fun listChildren(folderId: String, onlyFolders: Boolean): List<DriveFile> =
                created.filter { it.parents.contains(folderId) }
            override suspend fun getFile(fileId: String) = created.first { it.id == fileId }
            override suspend fun browseFolder(folderId: String) = throw UnsupportedOperationException()
            override suspend fun createFolder(parentId: String, name: String): DriveFile {
                seq++
                val f = DriveFile(
                    id = "fld-$seq",
                    name = name,
                    mimeType = "application/vnd.google-apps.folder",
                    parents = listOf(parentId),
                    isFolder = true,
                )
                created.add(f)
                return f
            }
            override suspend fun discoverFolders() = throw UnsupportedOperationException()
            override suspend fun downloadBytes(fileId: String, maxBytes: Long) = ByteArray(0)
            override suspend fun downloadFileToPath(fileId: String, destFile: File) = Unit
            override suspend fun uploadNewFile(parentId: String, name: String, mimeType: String, bytes: ByteArray) = throw UnsupportedOperationException()
            override suspend fun uploadLocalFile(parentId: String, remoteName: String, localFile: File, mimeType: String) = throw UnsupportedOperationException()
            override suspend fun updateFileContent(fileId: String, newName: String?, mimeType: String, bytes: ByteArray) = throw UnsupportedOperationException()
            override suspend fun moveFile(fileId: String, addParentId: String, removeParentId: String, newName: String?) = throw UnsupportedOperationException()
            override suspend fun deleteFile(fileId: String) = Unit
            override suspend fun getStorageQuota() = TransportQuota(known = false)
        }

        var savedPath = ""
        val first = GoogleDriveAuthGis.ensureAppRootBooksFolder(fakeDrive) { _, _, path -> savedPath = path }
        val second = GoogleDriveAuthGis.ensureAppRootBooksFolder(fakeDrive) { _, _, path -> savedPath = path }
        assertNotNull(first)
        assertEquals(first.id, second.id)
        assertEquals(2, created.size)
        assertTrue(savedPath.contains("MyReader"))
        assertTrue(savedPath.contains("Books"))
    }
}
