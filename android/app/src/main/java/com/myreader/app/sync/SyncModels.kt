package com.myreader.app.sync

import com.myreader.app.data.model.TextQuoteSelector
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

@Serializable
data class DriveToken(
    @SerialName("access_token") val accessToken: String = "",
    @SerialName("refresh_token") val refreshToken: String = "",
    @SerialName("token_type") val tokenType: String = "Bearer",
    val scope: String = "",
    @SerialName("expiry_unix_ms") val expiryUnixMs: Long = 0L,
    @SerialName("obtained_at_ms") val obtainedAtMs: Long = 0L,
    @SerialName("last_refresh_ms") val lastRefreshMs: Long = 0L,
) {
    fun needsRefresh(nowMs: Long = System.currentTimeMillis()): Boolean {
        if (accessToken.isBlank() || expiryUnixMs <= 0L) return true
        return nowMs + 60_000L >= expiryUnixMs
    }
}

@Serializable
data class DriveConfig(
    @SerialName("client_id") val clientId: String = "",
    @SerialName("client_secret") val clientSecret: String = "",
    @SerialName("account_email") val accountEmail: String = "",
    @SerialName("account_name") val accountName: String = "",
    @SerialName("needs_reconnect") val needsReconnect: Boolean = false,
    @SerialName("last_error") val lastError: String = "",
    @SerialName("books_folder_id") val booksFolderId: String = "",
    @SerialName("books_folder_name") val booksFolderName: String = "",
    @SerialName("books_folder_path") val booksFolderPath: String = "",
    @SerialName("updated_at_ms") val updatedAtMs: Long = 0L,
)

data class DriveSyncStatus(
    val hasCredentials: Boolean = false,
    val clientId: String = "",
    val hasClientSecret: Boolean = false,
    val connected: Boolean = false,
    val needsReconnect: Boolean = false,
    val lastError: String = "",
    val accountEmail: String = "",
    val accountName: String = "",
    val tokenExpiryMs: Long = 0L,
    val hasRefreshToken: Boolean = false,
    val booksFolderId: String = "",
    val booksFolderName: String = "",
    val booksFolderPath: String = "",
)

data class DriveFile(
    val id: String,
    val name: String,
    val mimeType: String = "",
    val size: Long = 0L,
    val md5Checksum: String = "",
    val modifiedTime: String = "",
    val modifiedMs: Long = 0L,
    val parents: List<String> = emptyList(),
    val trashed: Boolean = false,
    val isFolder: Boolean = false,
)

data class DriveBreadcrumb(
    val id: String,
    val name: String,
)

data class FolderListing(
    val current: DriveFile,
    val breadcrumbs: List<DriveBreadcrumb>,
    val folders: List<DriveFile>,
    val files: List<DriveFile>,
)

data class FolderCandidate(
    val id: String,
    val name: String,
    val path: String,
    val reason: String,
    val score: Int,
)

data class DiscoveryResult(
    val booksCandidates: List<FolderCandidate> = emptyList(),
)

data class SyncProgressState(
    val visible: Boolean = false,
    val phase: String = "idle", // "idle" | "library" | "positions" | "done" | "error"
    val title: String = "",
    val detail: String = "",
    val progress: Int = 0,
)

data class SyncSummary(
    val downloaded: Int = 0,
    val uploaded: Int = 0,
    val linked: Int = 0,
    val remoteOnlyCount: Int = 0,
    val positionsPulled: Int = 0,
    val positionsPushed: Int = 0,
    val bookmarksSynced: Int = 0,
    val quotesPulled: Int = 0,
    val quotesPushed: Int = 0,
    val layersPulled: Int = 0,
    val vocabPulled: Int = 0,
    val vocabPushed: Int = 0,
    val queueFlushed: Int = 0,
    val queueRemaining: Int = 0,
    val errors: List<String> = emptyList(),
    val finishedAtMs: Long = 0L,
)

class DriveApiException(
    val statusCode: Int,
    val errorCode: String = "",
    override val message: String,
    val retryAfterMs: Long? = null,
) : Exception(message)

class DriveNotConnectedException(message: String = "Аккаунт Google Drive не подключён") : Exception(message)
class DriveNotConfiguredException(message: String = "Не настроен OAuth Client ID для Google Drive") : Exception(message)
class DriveNeedsReconnectException(message: String = "Требуется переподключение к Google Drive") : Exception(message)
class DriveAuthCancelledException(message: String = "Авторизация отменена") : Exception(message)

/**
 * Sidecar synchronization state stored as `myreader_sync_state.json` on Google Drive.
 * Preserves exact [TextQuoteSelector] anchors and bookmarks/quotes across devices without
 * interfering with `.po` position files.
 */
@Serializable
data class MyReaderSyncEnvelope(
    val schemaVersion: Int = 1,
    val updatedAtMs: Long = 0L,
    val positions: List<SyncedBookAnchor> = emptyList(),
    val bookmarks: List<SyncedBookmark> = emptyList(),
)

@Serializable
data class SyncedBookAnchor(
    val fileMd5: String = "",
    val filename: String = "",
    val syncTimestampMs: Long = 0L,
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val progressPercent: Double = 0.0,
    val textAnchor: TextQuoteSelector = TextQuoteSelector(),
)

@Serializable
data class SyncedBookmark(
    val syncId: String,
    val bookMd5: String = "",
    val bookFilename: String = "",
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val textAnchor: TextQuoteSelector = TextQuoteSelector(),
    val excerpt: String = "",
    val note: String = "",
    val progressPercent: Double = 0.0,
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
    val deletedAt: Long = 0L,
)

object OAuthCredentialsParser {
    private val json = Json { ignoreUnknownKeys = true }

    data class ParsedCredentials(
        val clientId: String,
        val clientSecret: String,
    )

    fun parse(rawJson: String): ParsedCredentials {
        val root: JsonObject = runCatching {
            json.parseToJsonElement(rawJson).jsonObject
        }.getOrElse {
            throw IllegalArgumentException("Некорректный JSON-файл учётных данных: ${it.message}")
        }

        val type = root["type"]?.jsonPrimitive?.contentOrNull
        if (type == "service_account") {
            throw IllegalArgumentException(
                "Выбран ключ сервисного аккаунта (service_account); создайте OAuth 2.0 Client ID типа «Desktop app»."
            )
        }

        val installed = root["installed"]?.jsonObject
        if (installed != null) {
            val id = installed["client_id"]?.jsonPrimitive?.contentOrNull?.trim().orEmpty()
            val secret = installed["client_secret"]?.jsonPrimitive?.contentOrNull?.trim().orEmpty()
            if (id.isNotEmpty()) {
                return ParsedCredentials(clientId = id, clientSecret = secret)
            }
        }

        val web = root["web"]?.jsonObject
        if (web != null && !web["client_id"]?.jsonPrimitive?.contentOrNull.isNullOrBlank()) {
            throw IllegalArgumentException(
                "Выбран OAuth-клиент типа «Web application»; для loopback 127.0.0.1 создайте клиент типа «Desktop app»."
            )
        }

        val directId = root["client_id"]?.jsonPrimitive?.contentOrNull?.trim().orEmpty()
        val directSecret = root["client_secret"]?.jsonPrimitive?.contentOrNull?.trim().orEmpty()
        if (directId.isNotEmpty()) {
            return ParsedCredentials(clientId = directId, clientSecret = directSecret)
        }

        throw IllegalArgumentException("В файле не найден client_id для Desktop OAuth-клиента")
    }
}
