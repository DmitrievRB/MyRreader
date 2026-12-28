package com.myreader.app.sync.transport

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.DriveConfig
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets

/**
 * Represents a paired desktop host for direct LAN synchronization.
 */
@Serializable
data class PairedDevice(
    val deviceId: String,
    val name: String,
    val pairedAtMs: Long,
)

/**
 * Active synchronization profile mirrored from Go `internal/sync/profile.go`
 * with Android-specific [wifiOnlyForBooks].
 */
@Serializable
data class SyncProfile(
    val activeTransport: String = "",
    val rootPath: String = "",
    val syncMetadata: Boolean = true,
    val syncBookFiles: Boolean = true,
    val wifiOnlyForBooks: Boolean = false,
    val lastSyncAt: Long = 0L,
    val deviceId: String = "",
    val pairedDevices: List<PairedDevice> = emptyList(),
    val transportParams: Map<String, String> = emptyMap(),
)

/**
 * Persists [SyncProfile] in `sync_profile.json` inside [AppStorage.rootDir].
 * Automatically migrates legacy Google Drive settings into `gdrive_legacy` on first load.
 */
class SyncProfileStore(
    private val storage: AppStorage,
    private val json: Json = defaultJson,
) {
    private val lock = Any()
    private val profileFile: File
        get() = File(storage.rootDir, PROFILE_FILE_NAME)

    fun load(): SyncProfile? = synchronized(lock) {
        if (!profileFile.isFile) return null
        return runCatching {
            val raw = stripBom(profileFile.readText(StandardCharsets.UTF_8))
            json.decodeFromString(SyncProfile.serializer(), raw)
        }.getOrNull()
    }

    fun save(profile: SyncProfile) = synchronized(lock) {
        val raw = json.encodeToString(SyncProfile.serializer(), profile).toByteArray(StandardCharsets.UTF_8)
        storage.writeAtomically(profileFile) { it.write(raw) }
    }

    fun loadOrMigrate(
        legacyDriveConfig: DriveConfig?,
        legacyHasToken: Boolean,
        defaultDeviceId: String = "",
    ): SyncProfile = synchronized(lock) {
        val existing = load()
        if (existing != null) {
            if (existing.deviceId.isBlank() && defaultDeviceId.isNotBlank()) {
                val updated = existing.copy(deviceId = defaultDeviceId.trim())
                save(updated)
                return updated
            }
            return existing
        }

        val hasLegacyCfg = legacyDriveConfig != null && (
            legacyDriveConfig.booksFolderId.isNotBlank() || legacyDriveConfig.clientId.isNotBlank()
            )
        val params = buildMap {
            if (!legacyDriveConfig?.booksFolderName.isNullOrBlank()) {
                put("booksFolderName", legacyDriveConfig!!.booksFolderName.trim())
            }
            if (!legacyDriveConfig?.booksFolderPath.isNullOrBlank()) {
                put("booksFolderPath", legacyDriveConfig!!.booksFolderPath.trim())
            }
        }
        val migrated = SyncProfile(
            activeTransport = if (legacyHasToken) TRANSPORT_GDRIVE_LEGACY else "",
            rootPath = if (legacyHasToken && hasLegacyCfg) legacyDriveConfig!!.booksFolderId.trim() else "",
            syncMetadata = true,
            syncBookFiles = true,
            wifiOnlyForBooks = false,
            deviceId = defaultDeviceId.trim(),
            transportParams = if (legacyHasToken) params else emptyMap(),
        )
        save(migrated)
        return migrated
    }

    private fun stripBom(s: String): String =
        if (s.startsWith("\uFEFF")) s.substring(1) else s

    companion object {
        const val PROFILE_FILE_NAME = "sync_profile.json"
        const val TRANSPORT_GDRIVE_LEGACY = "gdrive_legacy"
        const val TRANSPORT_YANDEX = "yandex"
        const val TRANSPORT_YANDEX_WEBDAV = "yandex_webdav"
        const val TRANSPORT_GDRIVE = "gdrive"
        const val TRANSPORT_DIRECT = "direct"

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            prettyPrint = true
        }
    }
}
