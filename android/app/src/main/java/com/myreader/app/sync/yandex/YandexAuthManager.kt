package com.myreader.app.sync.yandex

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import com.myreader.app.sync.SyncCredentialStore
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.TransportException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.ReceiveChannel
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64

/**
 * Zero-dependency Yandex OAuth manager supporting Device Code Flow (primary),
 * PKCE + verification_code fallback, single-shot token refresh, and encrypted
 * persistence in [SyncCredentialStore] under key `yandex`.
 */
class YandexAuthManager(
    private val credentialStore: SyncCredentialStore,
    private val clientId: String,
    private val clientSecret: String = "",
    private val oauthBaseUrl: String = DEFAULT_OAUTH_BASE_URL,
    private val secretKey: String = SyncProfileStore.TRANSPORT_YANDEX,
    private val nowMs: () -> Long = { System.currentTimeMillis() },
    private val json: Json = defaultJson,
    private val openBrowser: ((String) -> Unit)? = null,
) : YandexTokenSource {
    private val mutex = Mutex()

    fun isConnected(): Boolean {
        val tok = loadToken() ?: return false
        return tok.accessToken.isNotBlank()
    }

    fun hasClientId(): Boolean = clientId.isNotBlank()

    fun loadToken(): YandexToken? {
        val raw = credentialStore.getSecret(secretKey) ?: return null
        return runCatching { json.decodeFromString(YandexToken.serializer(), raw) }.getOrNull()
    }

    private fun saveToken(token: YandexToken) {
        credentialStore.setSecret(secretKey, json.encodeToString(YandexToken.serializer(), token))
    }

    fun disconnect() {
        credentialStore.deleteSecret(secretKey)
    }

    suspend fun startDeviceAuth(
        deviceId: String = "",
        deviceName: String = "MyReader Android",
        launchBrowser: Boolean = false,
    ): YandexDeviceCodeResponse = withContext(Dispatchers.IO) {
        if (clientId.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: client_id не задан")
        }
        val params = linkedMapOf(
            "client_id" to clientId.trim(),
            "scope" to DEFAULT_SCOPE,
        )
        if (deviceId.isNotBlank()) params["device_id"] = deviceId.trim()
        if (deviceName.isNotBlank()) params["device_name"] = deviceName.trim()

        val (code, body) = postForm("${oauthBaseUrl.trimEnd('/')}/device/code", params)
        if (code !in 200..299) {
            val err = runCatching { json.decodeFromString(YandexOAuthTokenResponse.serializer(), body) }.getOrNull()
            throw TransportException.Unauthorized(
                "yandex oauth: device/code HTTP $code (${formatOAuthError(err?.error, err?.errorDescription)})"
            )
        }
        val parsed = json.decodeFromString(YandexDeviceCodeResponse.serializer(), body)
        if (launchBrowser && parsed.verificationUrl.isNotBlank()) {
            openBrowser?.invoke(parsed.verificationUrl)
        }
        parsed
    }

    suspend fun pollDeviceToken(
        deviceCode: String,
        intervalMs: Long = 5_000L,
        expiresInSec: Int = 300,
        wakeSignal: ReceiveChannel<Unit>? = null,
    ): YandexToken = withContext(Dispatchers.IO) {
        val trimmedCode = deviceCode.trim()
        require(trimmedCode.isNotEmpty()) { "deviceCode не может быть пустым" }
        var pollDelay = if (intervalMs > 0L) intervalMs else 5_000L
        val deadlineMs = if (expiresInSec > 0) nowMs() + expiresInSec * 1_000L else Long.MAX_VALUE
        var lastOfflineError: TransportException.Offline? = null
        var lastHttpCallMs = 0L

        suspend fun waitBeforeNextPoll(delayMs: Long, wasOffline: Boolean) {
            if (wakeSignal == null) {
                delay(delayMs)
                return
            }
            val woken = withTimeoutOrNull(delayMs) { wakeSignal.receive() } != null
            if (woken && !wasOffline) {
                val gap = 1_500L - (nowMs() - lastHttpCallMs)
                if (gap > 0L) delay(gap)
            }
        }

        while (true) {
            val params = linkedMapOf(
                "grant_type" to "device_code",
                "code" to trimmedCode,
                "client_id" to clientId.trim(),
            )
            if (clientSecret.isNotBlank()) {
                params["client_secret"] = clientSecret.trim()
            }
            val (code, body) = try {
                postForm("${oauthBaseUrl.trimEnd('/')}/token", params)
            } catch (offline: TransportException.Offline) {
                lastOfflineError = offline
                if (nowMs() >= deadlineMs) {
                    throw offline
                }
                waitBeforeNextPoll(pollDelay, wasOffline = true)
                continue
            }
            lastOfflineError = null
            lastHttpCallMs = nowMs()
            val parsed = parseTokenResponse(body)
            if (code in 200..299 && parsed.accessToken.isNotBlank()) {
                val tok = buildToken(parsed, "")
                mutex.withLock { saveToken(tok) }
                return@withContext tok
            }
            if (code in 500..599) {
                if (nowMs() >= deadlineMs) {
                    throw TransportException.Offline("yandex oauth: HTTP $code")
                }
                waitBeforeNextPoll(pollDelay, wasOffline = true)
                continue
            }
            when (parsed.error) {
                "authorization_pending" -> Unit
                "slow_down" -> pollDelay += 5_000L
                "expired_token" -> throw TransportException.Unauthorized("yandex oauth: device_code истёк")
                "access_denied" -> throw TransportException.Forbidden("yandex oauth: доступ отклонён")
                else -> throw TransportException.Unauthorized(
                    "yandex oauth: device token HTTP $code (${formatOAuthError(parsed.error, parsed.errorDescription)})"
                )
            }
            if (nowMs() >= deadlineMs) {
                throw lastOfflineError ?: TransportException.Unauthorized("yandex oauth: device_code истёк")
            }
            waitBeforeNextPoll(pollDelay, wasOffline = false)
        }
        @Suppress("UNREACHABLE_CODE")
        error("unreachable")
    }

    fun generatePkce(): YandexPkcePair {
        val bytes = ByteArray(32)
        SecureRandom().nextBytes(bytes)
        val encoder = Base64.getUrlEncoder().withoutPadding()
        val verifier = encoder.encodeToString(bytes)
        val digest = MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray(StandardCharsets.US_ASCII))
        val challenge = encoder.encodeToString(digest)
        return YandexPkcePair(verifier = verifier, challenge = challenge)
    }

    fun buildAuthorizeUrl(codeChallenge: String = "", state: String = ""): String {
        if (clientId.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: client_id не задан")
        }
        val query = linkedMapOf(
            "response_type" to "code",
            "client_id" to clientId.trim(),
            "redirect_uri" to VERIFICATION_CODE_REDIRECT_URI,
            "scope" to DEFAULT_SCOPE,
        )
        if (codeChallenge.isNotBlank()) {
            query["code_challenge"] = codeChallenge.trim()
            query["code_challenge_method"] = "S256"
        }
        if (state.isNotBlank()) {
            query["state"] = state.trim()
        }
        val qs = query.entries.joinToString("&") { (k, v) -> "${enc(k)}=${enc(v)}" }
        return "${oauthBaseUrl.trimEnd('/')}/authorize?$qs"
    }

    suspend fun exchangeCode(code: String, codeVerifier: String = ""): YandexToken = withContext(Dispatchers.IO) {
        val trimmedCode = code.trim()
        require(trimmedCode.isNotEmpty()) { "code не может быть пустым" }
        if (clientId.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: client_id не задан")
        }
        val params = linkedMapOf(
            "grant_type" to "authorization_code",
            "code" to trimmedCode,
            "client_id" to clientId.trim(),
            "redirect_uri" to VERIFICATION_CODE_REDIRECT_URI,
        )
        if (codeVerifier.isNotBlank()) params["code_verifier"] = codeVerifier.trim()
        if (clientSecret.isNotBlank()) params["client_secret"] = clientSecret.trim()

        val (status, body) = postForm("${oauthBaseUrl.trimEnd('/')}/token", params)
        val parsed = parseTokenResponse(body)
        if (status !in 200..299 || parsed.accessToken.isBlank()) {
            throw TransportException.Unauthorized(
                "yandex oauth: exchange HTTP $status (${formatOAuthError(parsed.error, parsed.errorDescription)})"
            )
        }
        val tok = buildToken(parsed, "")
        mutex.withLock { saveToken(tok) }
        tok
    }

    override suspend fun accessToken(): String {
        val tok = mutex.withLock { loadToken() } ?: throw TransportException.Unauthorized("yandex oauth: требуется вход")
        if (!tok.isExpired(nowMs())) {
            return tok.accessToken
        }
        if (tok.refreshToken.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: токен истёк")
        }
        return refresh().accessToken
    }

    override suspend fun refresh(): YandexToken = withContext(Dispatchers.IO) {
        val current = mutex.withLock { loadToken() }
            ?: throw TransportException.Unauthorized("yandex oauth: нет сохранённого токена")
        if (current.refreshToken.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: отсутствует refresh_token")
        }
        if (clientId.isBlank()) {
            throw TransportException.Unauthorized("yandex oauth: client_id не задан")
        }
        val params = linkedMapOf(
            "grant_type" to "refresh_token",
            "refresh_token" to current.refreshToken,
            "client_id" to clientId.trim(),
        )
        if (clientSecret.isNotBlank()) params["client_secret"] = clientSecret.trim()

        val (status, body) = postForm("${oauthBaseUrl.trimEnd('/')}/token", params)
        val parsed = parseTokenResponse(body)
        if (status !in 200..299 || parsed.accessToken.isBlank()) {
            throw TransportException.Unauthorized(
                "yandex oauth: refresh HTTP $status (${formatOAuthError(parsed.error, parsed.errorDescription)})"
            )
        }
        val next = buildToken(parsed, current.refreshToken)
        mutex.withLock { saveToken(next) }
        next
    }

    private fun buildToken(resp: YandexOAuthTokenResponse, fallbackRefresh: String): YandexToken {
        val expiresAt = if (resp.expiresIn > 0L) nowMs() + resp.expiresIn * 1_000L else 0L
        return YandexToken(
            accessToken = resp.accessToken.trim(),
            refreshToken = resp.refreshToken.trim().ifBlank { fallbackRefresh.trim() },
            tokenType = resp.tokenType.trim().ifBlank { "bearer" },
            expiresAtMs = expiresAt,
        )
    }

    private fun parseTokenResponse(body: String): YandexOAuthTokenResponse {
        if (body.isBlank()) return YandexOAuthTokenResponse()
        return runCatching { json.decodeFromString(YandexOAuthTokenResponse.serializer(), body) }
            .getOrDefault(YandexOAuthTokenResponse())
    }

    private fun postForm(urlString: String, params: Map<String, String>): Pair<Int, String> {
        val payload = params.entries.joinToString("&") { (k, v) -> "${enc(k)}=${enc(v)}" }
            .toByteArray(StandardCharsets.UTF_8)
        var conn: HttpURLConnection? = null
        return try {
            conn = (URL(urlString).openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                connectTimeout = 20_000
                readTimeout = 30_000
                doOutput = true
                setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
                setRequestProperty("Accept", "application/json")
                setRequestProperty("Connection", "close")
                setFixedLengthStreamingMode(payload.size)
            }
            conn.outputStream.use { it.write(payload) }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() } ?: ""
            code to body
        } catch (ce: CancellationException) {
            throw ce
        } catch (ioe: IOException) {
            throw TransportException.Offline("yandex oauth: ошибка сети: ${ioe.message}", ioe)
        } finally {
            conn?.disconnect()
        }
    }

    private fun enc(value: String): String = URLEncoder.encode(value, StandardCharsets.UTF_8.name())

    private fun formatOAuthError(code: String?, desc: String?): String {
        val c = code?.trim().orEmpty()
        val d = desc?.trim().orEmpty()
        return when {
            c.isEmpty() && d.isEmpty() -> "unknown_error"
            d.isEmpty() -> c
            c.isEmpty() -> d
            else -> "$c: $d"
        }
    }

    companion object {
        const val DEFAULT_OAUTH_BASE_URL = "https://oauth.yandex.ru"
        const val VERIFICATION_CODE_REDIRECT_URI = "https://oauth.yandex.ru/verification_code"
        const val DEFAULT_SCOPE = "cloud_api:disk.app_folder cloud_api:disk.info"

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            coerceInputValues = true
        }

        /** Opens [url] in a Chrome Custom Tab (zero-dependency extra) or falls back to system browser. */
        fun openInCustomTabOrBrowser(context: Context, url: String) {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                putExtras(
                    Bundle().apply {
                        putBinder("android.support.customtabs.extra.SESSION", null)
                    }
                )
            }
            context.startActivity(intent)
        }

        fun maskSecret(value: String): String {
            val trimmed = value.trim()
            if (trimmed.isEmpty()) return ""
            if (trimmed.length <= 6) return "***"
            return "${trimmed.take(3)}***${trimmed.takeLast(3)}"
        }
    }
}
