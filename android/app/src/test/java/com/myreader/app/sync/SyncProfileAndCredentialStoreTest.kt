package com.myreader.app.sync

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class SyncProfileAndCredentialStoreTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun `profile store auto-migrates legacy drive config and persists wifiOnlyForBooks`() {
        val storage = AppStorage(tempFolder.newFolder("files"), tempFolder.newFolder("cache")).apply {
            ensureDirectories()
        }
        val store = SyncProfileStore(storage)
        val migrated = store.loadOrMigrate(
            legacyDriveConfig = DriveConfig(
                clientId = "client-123",
                booksFolderId = "folder-abc",
                booksFolderName = "Books",
                booksFolderPath = "My Drive / Books",
            ),
            legacyHasToken = true,
            defaultDeviceId = "android-dev-1",
        )
        assertEquals(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY, migrated.activeTransport)
        assertEquals("folder-abc", migrated.rootPath)
        assertEquals("android-dev-1", migrated.deviceId)
        assertEquals("Books", migrated.transportParams["booksFolderName"])
        assertFalse(migrated.wifiOnlyForBooks)

        val updated = migrated.copy(wifiOnlyForBooks = true, syncBookFiles = false)
        store.save(updated)
        val reloaded = store.load()
        assertEquals(updated, reloaded)
    }

    @Test
    fun `profile store does not migrate legacy drive config without token`() {
        val storage = AppStorage(tempFolder.newFolder("files_notok"), tempFolder.newFolder("cache_notok")).apply {
            ensureDirectories()
        }
        val store = SyncProfileStore(storage)
        val migrated = store.loadOrMigrate(
            legacyDriveConfig = DriveConfig(
                clientId = "client-123",
                booksFolderId = "folder-abc",
            ),
            legacyHasToken = false,
            defaultDeviceId = "android-dev-2",
        )
        assertEquals("", migrated.activeTransport)
        assertEquals("", migrated.rootPath)
        assertTrue(migrated.transportParams.isEmpty())
    }

    @Test
    fun `credential store supports CRUD, legacy migration and soft recovery on corrupt ciphertext`() {
        val storage = AppStorage(tempFolder.newFolder("files"), tempFolder.newFolder("cache")).apply {
            ensureDirectories()
        }
        val legacyDrive = DriveCredentialStore(storage)
        legacyDrive.saveCredentials("cid", "csec")
        legacyDrive.saveToken(
            DriveToken(
                accessToken = "acc-legacy",
                refreshToken = "ref-legacy",
                expiryUnixMs = 999_999_999_999L,
            )
        )

        val syncStore = SyncCredentialStore(storage, legacyDriveStore = legacyDrive)
        assertTrue(syncStore.hasSecret(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY))
        assertTrue(syncStore.getSecret(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY)!!.contains("ref-legacy"))

        syncStore.setSecret("yandex", "{\"access_token\":\"ya-tok\"}")
        assertEquals("{\"access_token\":\"ya-tok\"}", syncStore.getSecret("yandex"))
        assertTrue(syncStore.listTransportIds().contains("yandex"))

        syncStore.deleteSecret("yandex")
        assertNull(syncStore.getSecret("yandex"))

        // Simulate unreadable/corrupt secrets file (e.g. moved across devices with different key).
        val brokenCipher = object : SecretCipher {
            override fun encrypt(plain: ByteArray): ByteArray = plain
            override fun decrypt(cipherText: ByteArray): ByteArray = error("key mismatch")
        }
        File(storage.rootDir, SyncCredentialStore.SECRETS_FILE_NAME).writeBytes(byteArrayOf(1, 2, 3, 4))
        val recovered = SyncCredentialStore(storage, cipher = brokenCipher)
        assertNull(recovered.getSecret("yandex"))
    }
}
