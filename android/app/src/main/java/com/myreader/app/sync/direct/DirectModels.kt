package com.myreader.app.sync.direct

import kotlinx.serialization.Serializable

@Serializable
data class DirectPairingQrPayload(
    val v: Int = 1,
    val ip: String = "",
    val port: Int = 48731,
    val pairToken: String = "",
    val deviceId: String = "",
    val deviceName: String = "",
    val certFp: String = "",
)

@Serializable
data class DirectConnectionConfig(
    val host: String = "",
    val port: Int = 48731,
    val deviceId: String = "",
    val deviceName: String = "",
    val certFp: String = "",
    val sharedSecret: String = "",
    val sas: String = "",
) {
    val isConfigured: Boolean
        get() = host.isNotBlank() && port > 0 && certFp.isNotBlank() && sharedSecret.isNotBlank()

    fun baseUrl(): String = "https://${host.trim()}:$port"
}

@Serializable
data class DirectPairExchangeRequest(
    val pairToken: String = "",
    val code: String = "",
    val clientDeviceId: String = "",
    val clientName: String = "",
)

@Serializable
data class DirectPairExchangeResponse(
    val sharedSecret: String = "",
    val deviceId: String = "",
    val deviceName: String = "",
    val certFp: String = "",
    val sas: String = "",
)

@Serializable
data class DirectPingResponse(
    val protocolVersion: Int = 1,
    val deviceId: String = "",
    val deviceName: String = "",
    val usedBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val freeBytes: Long = 0L,
    val quotaKnown: Boolean = false,
)

@Serializable
data class DirectRemoteFileDto(
    val path: String = "",
    val name: String = "",
    val size: Long = 0L,
    val md5: String = "",
    val sha256: String = "",
    val modTimeMs: Long = 0L,
    val etag: String = "",
    val isDir: Boolean = false,
)

@Serializable
data class DirectListResponse(
    val items: List<DirectRemoteFileDto> = emptyList(),
)

@Serializable
data class DirectMoveRequest(
    val from: String,
    val to: String,
)

@Serializable
data class DirectApiErrorBody(
    val error: String = "",
    val code: String = "",
)
