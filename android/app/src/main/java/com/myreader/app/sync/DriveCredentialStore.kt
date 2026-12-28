package com.myreader.app.sync

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import com.myreader.app.data.storage.AppStorage
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.ByteBuffer
import java.nio.charset.StandardCharsets
import java.security.KeyStore
import java.security.MessageDigest
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

interface SecretCipher {
    fun encrypt(plain: ByteArray): ByteArray
    fun decrypt(cipherText: ByteArray): ByteArray
}

/**
 * Encrypts OAuth tokens and credentials using an AES-256-GCM key stored in AndroidKeyStore.
 * Falls back cleanly to pass-through encoding only if AndroidKeyStore is unavailable (e.g. JVM unit tests).
 */
class AndroidKeyStoreCipher(
    private val keyAlias: String = DEFAULT_KEY_ALIAS,
) : SecretCipher {

    override fun encrypt(plain: ByteArray): ByteArray {
        val secretKey = getOrCreateKey() ?: return wrapPlain(plain)
        return runCatching {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, secretKey)
            val iv = cipher.iv
            val encrypted = cipher.doFinal(plain)
            ByteBuffer.allocate(MAGIC_ENC.size + 4 + iv.size + encrypted.size).apply {
                put(MAGIC_ENC)
                putInt(iv.size)
                put(iv)
                put(encrypted)
            }.array()
        }.getOrElse { wrapPlain(plain) }
    }

    override fun decrypt(cipherText: ByteArray): ByteArray {
        if (cipherText.size < MAGIC_ENC.size) return cipherText
        if (cipherText.copyOfRange(0, MAGIC_PLAIN.size).contentEquals(MAGIC_PLAIN)) {
            return cipherText.copyOfRange(MAGIC_PLAIN.size, cipherText.size)
        }
        if (!cipherText.copyOfRange(0, MAGIC_ENC.size).contentEquals(MAGIC_ENC)) {
            return cipherText
        }
        val secretKey = getOrCreateKey()
            ?: throw IllegalStateException("AndroidKeyStore ключ недоступен для расшифровки токенов")
        val buf = ByteBuffer.wrap(cipherText, MAGIC_ENC.size, cipherText.size - MAGIC_ENC.size)
        val ivLen = buf.int
        require(ivLen in 8..32) { "Некорректная длина IV ($ivLen)" }
        val iv = ByteArray(ivLen)
        buf.get(iv)
        val encrypted = ByteArray(buf.remaining())
        buf.get(encrypted)

        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(GCM_TAG_BITS, iv))
        return cipher.doFinal(encrypted)
    }

    private fun wrapPlain(plain: ByteArray): ByteArray = MAGIC_PLAIN + plain

    private fun getOrCreateKey(): SecretKey? {
        return runCatching {
            val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            val existing = ks.getKey(keyAlias, null) as? SecretKey
            if (existing != null) return@runCatching existing

            val keyGen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
            val spec = KeyGenParameterSpec.Builder(
                keyAlias,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
            keyGen.init(spec)
            keyGen.generateKey()
        }.getOrNull()
    }

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val DEFAULT_KEY_ALIAS = "myreader_gdrive_secret_key"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_TAG_BITS = 128
        private val MAGIC_ENC = byteArrayOf('M'.code.toByte(), 'R'.code.toByte(), 'E'.code.toByte(), 1)
        private val MAGIC_PLAIN = byteArrayOf('M'.code.toByte(), 'R'.code.toByte(), 'P'.code.toByte(), 1)
    }
}

class PortableAesGcmCipher(
    private val legacyCipher: SecretCipher = AndroidKeyStoreCipher(),
) : SecretCipher {
    private val random = SecureRandom()
    private val portableKey: SecretKeySpec by lazy {
        val digest = MessageDigest.getInstance("SHA-256")
            .digest(KEY_SEED.toByteArray(StandardCharsets.UTF_8))
        SecretKeySpec(digest, "AES")
    }

    override fun encrypt(plain: ByteArray): ByteArray {
        val iv = ByteArray(IV_LEN_BYTES).also { random.nextBytes(it) }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, portableKey, GCMParameterSpec(GCM_TAG_BITS, iv))
        val encrypted = cipher.doFinal(plain)
        return ByteBuffer.allocate(MAGIC_PORTABLE.size + 4 + iv.size + encrypted.size).apply {
            put(MAGIC_PORTABLE)
            putInt(iv.size)
            put(iv)
            put(encrypted)
        }.array()
    }

    override fun decrypt(cipherText: ByteArray): ByteArray {
        if (cipherText.size < MAGIC_PORTABLE.size) return cipherText
        if (cipherText.copyOfRange(0, MAGIC_PORTABLE.size).contentEquals(MAGIC_PORTABLE)) {
            val buf = ByteBuffer.wrap(
                cipherText,
                MAGIC_PORTABLE.size,
                cipherText.size - MAGIC_PORTABLE.size,
            )
            val ivLen = buf.int
            require(ivLen in 8..32) { "Некорректная длина IV ($ivLen)" }
            val iv = ByteArray(ivLen)
            buf.get(iv)
            val encrypted = ByteArray(buf.remaining())
            buf.get(encrypted)

            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, portableKey, GCMParameterSpec(GCM_TAG_BITS, iv))
            return cipher.doFinal(encrypted)
        }
        return legacyCipher.decrypt(cipherText)
    }

    fun needsMigration(bytes: ByteArray): Boolean {
        return bytes.size >= MAGIC_PORTABLE.size &&
            !bytes.copyOfRange(0, MAGIC_PORTABLE.size).contentEquals(MAGIC_PORTABLE)
    }

    companion object {
        private const val KEY_SEED = "MyRreader.PortableDriveCipher.v1::com.myreader.app::2026"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_TAG_BITS = 128
        private const val IV_LEN_BYTES = 12
        private val MAGIC_PORTABLE = byteArrayOf('M'.code.toByte(), 'R'.code.toByte(), 'K'.code.toByte(), 1)
    }
}

class DriveCredentialStore(
    private val storage: AppStorage,
    private val cipher: SecretCipher = PortableAesGcmCipher(),
    private val json: Json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        prettyPrint = false
    },
) {
    private val lock = Any()
    private val configFile: File
        get() = File(storage.rootDir, CONFIG_FILE_NAME)
    private val tokenFile: File
        get() = File(storage.rootDir, TOKEN_FILE_NAME)

    private var config: DriveConfig = DriveConfig()
    private var token: DriveToken? = null

    init {
        loadFromDisk()
    }

    fun reloadFromDisk(): DriveSyncStatus {
        loadFromDisk()
        return status()
    }

    private fun loadFromDisk() {
        synchronized(lock) {
            if (configFile.exists()) {
                runCatching {
                    val bytes = configFile.readBytes()
                    val raw = cipher.decrypt(bytes)
                    config = json.decodeFromString(DriveConfig.serializer(), String(raw, StandardCharsets.UTF_8))
                    if ((cipher as? PortableAesGcmCipher)?.needsMigration(bytes) == true) {
                        runCatching { persistConfigLocked() }
                    }
                }
            }
            if (tokenFile.exists()) {
                runCatching {
                    val bytes = tokenFile.readBytes()
                    val raw = cipher.decrypt(bytes)
                    val loaded = json.decodeFromString(DriveToken.serializer(), String(raw, StandardCharsets.UTF_8))
                    if (loaded.accessToken.isNotBlank() || loaded.refreshToken.isNotBlank()) {
                        token = loaded
                        if ((cipher as? PortableAesGcmCipher)?.needsMigration(bytes) == true) {
                            runCatching { persistTokenLocked() }
                        }
                    }
                }
            }
        }
    }

    fun getConfig(): DriveConfig = synchronized(lock) { config }

    fun getToken(): DriveToken? = synchronized(lock) { token }

    fun status(): DriveSyncStatus = synchronized(lock) { statusLocked() }

    private fun statusLocked(): DriveSyncStatus {
        val hasCreds = config.clientId.isNotBlank()
        val tok = token
        val hasToken = tok != null && (tok.refreshToken.isNotBlank() || tok.accessToken.isNotBlank())
        val connected = hasCreds && hasToken && !config.needsReconnect
        return DriveSyncStatus(
            hasCredentials = hasCreds,
            clientId = config.clientId,
            hasClientSecret = config.clientSecret.isNotBlank(),
            connected = connected,
            needsReconnect = config.needsReconnect,
            lastError = config.lastError,
            accountEmail = config.accountEmail,
            accountName = config.accountName,
            tokenExpiryMs = tok?.expiryUnixMs ?: 0L,
            hasRefreshToken = tok?.refreshToken?.isNotBlank() == true,
            booksFolderId = config.booksFolderId,
            booksFolderName = config.booksFolderName,
            booksFolderPath = config.booksFolderPath,
        )
    }

    fun saveCredentials(clientId: String, clientSecret: String): DriveSyncStatus {
        val cleanId = clientId.trim()
        val cleanSecret = clientSecret.trim()
        require(cleanId.isNotEmpty()) { "Client ID не может быть пустым" }

        synchronized(lock) {
            val nextSecret = when {
                cleanId != config.clientId -> cleanSecret
                cleanSecret.isNotEmpty() -> cleanSecret
                else -> config.clientSecret
            }
            config = config.copy(
                clientId = cleanId,
                clientSecret = nextSecret,
                lastError = "",
                updatedAtMs = System.currentTimeMillis(),
            )
            persistConfigLocked()
            return statusLocked()
        }
    }

    fun importCredentialsJson(rawJson: String): DriveSyncStatus {
        val parsed = OAuthCredentialsParser.parse(rawJson)
        return saveCredentials(parsed.clientId, parsed.clientSecret)
    }

    fun setFolders(
        booksId: String,
        booksName: String,
        booksPath: String,
    ): DriveSyncStatus {
        synchronized(lock) {
            config = config.copy(
                booksFolderId = booksId.trim(),
                booksFolderName = booksName.trim(),
                booksFolderPath = booksPath.trim(),
                updatedAtMs = System.currentTimeMillis(),
            )
            persistConfigLocked()
            return statusLocked()
        }
    }

    fun saveToken(newToken: DriveToken): DriveSyncStatus {
        synchronized(lock) {
            val merged = if (newToken.refreshToken.isBlank() && token?.refreshToken?.isNotBlank() == true) {
                newToken.copy(refreshToken = token!!.refreshToken)
            } else {
                newToken
            }
            token = merged
            config = config.copy(
                needsReconnect = false,
                lastError = "",
                updatedAtMs = System.currentTimeMillis(),
            )
            persistTokenLocked()
            persistConfigLocked()
            return statusLocked()
        }
    }

    fun updateAccountInfo(name: String, email: String): DriveSyncStatus {
        synchronized(lock) {
            config = config.copy(
                accountName = name.trim(),
                accountEmail = email.trim(),
                needsReconnect = false,
                lastError = "",
                updatedAtMs = System.currentTimeMillis(),
            )
            persistConfigLocked()
            return statusLocked()
        }
    }

    fun markNeedsReconnect(message: String) {
        synchronized(lock) {
            config = config.copy(
                needsReconnect = true,
                lastError = message,
                updatedAtMs = System.currentTimeMillis(),
            )
            persistConfigLocked()
        }
    }

    fun clearSession(): DriveSyncStatus {
        synchronized(lock) {
            token = null
            config = config.copy(
                accountName = "",
                accountEmail = "",
                needsReconnect = false,
                lastError = "",
                updatedAtMs = System.currentTimeMillis(),
            )
            if (tokenFile.exists()) {
                tokenFile.delete()
            }
            persistConfigLocked()
            return statusLocked()
        }
    }

    private fun persistConfigLocked() {
        val raw = json.encodeToString(DriveConfig.serializer(), config).toByteArray(StandardCharsets.UTF_8)
        val encrypted = cipher.encrypt(raw)
        storage.writeAtomically(configFile) { it.write(encrypted) }
    }

    private fun persistTokenLocked() {
        val tok = token ?: return
        val raw = json.encodeToString(DriveToken.serializer(), tok).toByteArray(StandardCharsets.UTF_8)
        val encrypted = cipher.encrypt(raw)
        storage.writeAtomically(tokenFile) { it.write(encrypted) }
    }

    companion object {
        const val CONFIG_FILE_NAME = "gdrive_config.dat"
        const val TOKEN_FILE_NAME = "gdrive_token.dat"
    }
}
