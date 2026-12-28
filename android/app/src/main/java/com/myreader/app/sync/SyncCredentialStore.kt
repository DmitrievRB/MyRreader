package com.myreader.app.sync

import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.transport.SyncProfileStore
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets

/**
 * Generalized encrypted per-transport secret store backed by [SecretCipher]
 * (`AndroidKeyStoreCipher` / `PortableAesGcmCipher`) in `sync_secrets.dat`.
 *
 * Preserves backward compatibility with legacy Google Drive files (`gdrive_token.dat` and
 * `gdrive_config.dat`) without requiring users to re-authenticate after upgrading.
 * If the encrypted file cannot be decrypted (e.g. restored on another device), it softens
 * to an empty secret map instead of crashing app startup.
 */
class SyncCredentialStore(
    private val storage: AppStorage,
    private val cipher: SecretCipher = PortableAesGcmCipher(),
    private val legacyDriveStore: DriveCredentialStore? = null,
    private val json: Json = defaultJson,
) {
    private val lock = Any()
    private val secretsFile: File
        get() = File(storage.rootDir, SECRETS_FILE_NAME)

    private var secrets: MutableMap<String, String> = linkedMapOf()
    private var loaded: Boolean = false
    private val mapSerializer = MapSerializer(String.serializer(), String.serializer())

    init {
        reloadFromDisk()
    }

    fun reloadFromDisk() {
        synchronized(lock) {
            loaded = true
            secrets = linkedMapOf()
            if (secretsFile.isFile) {
                val decoded = runCatching {
                    val bytes = secretsFile.readBytes()
                    val plain = cipher.decrypt(bytes)
                    json.decodeFromString(mapSerializer, String(plain, StandardCharsets.UTF_8))
                }.getOrNull()
                if (decoded != null) {
                    secrets.putAll(decoded)
                }
            }
            if (!secrets.containsKey(SyncProfileStore.TRANSPORT_GDRIVE_LEGACY)) {
                migrateLegacyDriveTokenLocked()
            }
        }
    }

    fun getSecret(transportId: String): String? = synchronized(lock) {
        if (!loaded) reloadFromDisk()
        val key = transportId.trim()
        if (key.isEmpty()) return null
        val direct = secrets[key]?.takeIf { it.isNotBlank() }
        if (direct != null) return direct
        if (key == SyncProfileStore.TRANSPORT_GDRIVE_LEGACY) {
            return readLegacyDriveTokenJsonLocked()
        }
        return null
    }

    fun hasSecret(transportId: String): Boolean = !getSecret(transportId).isNullOrBlank()

    fun setSecret(transportId: String, secretJson: String) {
        val key = transportId.trim()
        require(key.isNotEmpty()) { "transportId не может быть пустым" }
        synchronized(lock) {
            secrets[key] = secretJson
            persistLocked()
        }
    }

    fun deleteSecret(transportId: String) {
        val key = transportId.trim()
        if (key.isEmpty()) return
        synchronized(lock) {
            if (secrets.remove(key) != null) {
                persistLocked()
            }
        }
    }

    fun listTransportIds(): Set<String> = synchronized(lock) {
        secrets.keys.toSet()
    }

    fun getLegacyDriveConfig(): DriveConfig? =
        legacyDriveStore?.getConfig() ?: readLegacyDriveConfigFromFile()

    fun hasLegacyDriveToken(): Boolean =
        legacyDriveStore?.getToken()?.let { it.accessToken.isNotBlank() || it.refreshToken.isNotBlank() } == true ||
            !readLegacyDriveTokenJsonLocked().isNullOrBlank()

    private fun migrateLegacyDriveTokenLocked() {
        val tokJson = readLegacyDriveTokenJsonLocked() ?: return
        secrets[SyncProfileStore.TRANSPORT_GDRIVE_LEGACY] = tokJson
        runCatching { persistLocked() }
    }

    private fun readLegacyDriveTokenJsonLocked(): String? {
        legacyDriveStore?.getToken()?.let { tok ->
            if (tok.accessToken.isNotBlank() || tok.refreshToken.isNotBlank()) {
                return runCatching { json.encodeToString(DriveToken.serializer(), tok) }.getOrNull()
            }
        }
        val legacyFile = File(storage.rootDir, DriveCredentialStore.TOKEN_FILE_NAME)
        if (!legacyFile.isFile) return null
        return runCatching {
            val raw = cipher.decrypt(legacyFile.readBytes())
            val tok = json.decodeFromString(DriveToken.serializer(), String(raw, StandardCharsets.UTF_8))
            if (tok.accessToken.isNotBlank() || tok.refreshToken.isNotBlank()) {
                String(raw, StandardCharsets.UTF_8)
            } else {
                null
            }
        }.getOrNull()
    }

    private fun readLegacyDriveConfigFromFile(): DriveConfig? {
        val cfgFile = File(storage.rootDir, DriveCredentialStore.CONFIG_FILE_NAME)
        if (!cfgFile.isFile) return null
        return runCatching {
            val raw = cipher.decrypt(cfgFile.readBytes())
            json.decodeFromString(DriveConfig.serializer(), String(raw, StandardCharsets.UTF_8))
        }.getOrNull()
    }

    private fun persistLocked() {
        val raw = json.encodeToString(mapSerializer, secrets).toByteArray(StandardCharsets.UTF_8)
        val encrypted = cipher.encrypt(raw)
        storage.writeAtomically(secretsFile) { it.write(encrypted) }
    }

    companion object {
        const val SECRETS_FILE_NAME = "sync_secrets.dat"

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            prettyPrint = false
        }
    }
}
