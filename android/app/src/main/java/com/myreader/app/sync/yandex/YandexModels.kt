package com.myreader.app.sync.yandex

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class YandexToken(
    @SerialName("access_token") val accessToken: String = "",
    @SerialName("refresh_token") val refreshToken: String = "",
    @SerialName("token_type") val tokenType: String = "bearer",
    @SerialName("expires_at") val expiresAtMs: Long = 0L,
) {
    fun isExpired(nowMs: Long, leewayMs: Long = 60_000L): Boolean {
        if (accessToken.isBlank()) return true
        if (expiresAtMs <= 0L) return false
        return nowMs + leewayMs >= expiresAtMs
    }
}

@Serializable
data class YandexOAuthTokenResponse(
    @SerialName("access_token") val accessToken: String = "",
    @SerialName("refresh_token") val refreshToken: String = "",
    @SerialName("token_type") val tokenType: String = "",
    @SerialName("expires_in") val expiresIn: Long = 0L,
    val error: String = "",
    @SerialName("error_description") val errorDescription: String = "",
)

@Serializable
data class YandexDeviceCodeResponse(
    @SerialName("device_code") val deviceCode: String = "",
    @SerialName("user_code") val userCode: String = "",
    @SerialName("verification_url") val verificationUrl: String = "",
    val interval: Int = 5,
    @SerialName("expires_in") val expiresIn: Int = 300,
)

@Serializable
data class YandexDiskInfo(
    @SerialName("total_space") val totalSpace: Long = 0L,
    @SerialName("used_space") val usedSpace: Long = 0L,
)

@Serializable
data class YandexLink(
    val href: String = "",
    val method: String = "",
    val templated: Boolean = false,
)

@Serializable
data class YandexOperation(
    val status: String = "",
)

@Serializable
data class YandexEmbeddedList(
    val items: List<YandexResource> = emptyList(),
    val limit: Int = 0,
    val offset: Int = 0,
    val total: Int = 0,
)

@Serializable
data class YandexResource(
    val name: String = "",
    val path: String = "",
    val type: String = "",
    val size: Long? = null,
    val md5: String = "",
    val sha256: String = "",
    val modified: String = "",
    val revision: Long = 0L,
    @SerialName("_embedded") val embedded: YandexEmbeddedList? = null,
)

@Serializable
data class YandexApiError(
    val error: String = "",
    val description: String = "",
    val message: String = "",
)

data class YandexPkcePair(
    val verifier: String,
    val challenge: String,
)

interface YandexTokenSource {
    suspend fun accessToken(): String
    suspend fun refresh(): YandexToken
}
