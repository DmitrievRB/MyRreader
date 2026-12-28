package com.myreader.app.sync

import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.TransportException
import java.util.Locale

enum class WizardStep(val number: Int) {
    CHOOSE_TRANSPORT(1),
    CONNECT(2),
    PROBE_AND_OPTIONS(3),
    MANAGE(4),
}

enum class SyncErrorAction {
    REAUTH,
    RETRY,
    OPEN_DISK,
    CHECK_WIFI,
}

data class SyncUiError(
    val code: String,
    val message: String,
    val actionLabel: String,
    val action: SyncErrorAction,
)

data class TransportOptionUi(
    val id: String,
    val title: String,
    val subtitle: String,
    val badge: String = "",
    val enabled: Boolean = true,
)

data class ProbeStepUi(
    val name: String,
    val ok: Boolean,
    val detail: String = "",
)

data class ProbeOutcome(
    val ok: Boolean = false,
    val transportId: String = "",
    val quotaKnown: Boolean = false,
    val usedBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val freeBytes: Long = 0L,
    val steps: List<ProbeStepUi> = emptyList(),
    val errorCode: String = "",
    val errorMessage: String = "",
)

data class SyncWizardUiState(
    val step: WizardStep = WizardStep.CHOOSE_TRANSPORT,
    val selectedTransport: String = SyncProfileStore.TRANSPORT_YANDEX,
    val changeConfirmOpen: Boolean = false,
    val probeBusy: Boolean = false,
    val probeOutcome: ProbeOutcome? = null,
    val error: SyncUiError? = null,
    val syncMetadata: Boolean = true,
    val syncBookFiles: Boolean = true,
    val wifiOnlyForBooks: Boolean = true,
)

object SyncWizardState {
    const val CHANGE_TRANSPORT_WARNING =
        "Ваша библиотека на этом устройстве и файлы в прежнем хранилище не удаляются. Новое хранилище будет заполнено из этой библиотеки."

    const val STORAGE_PRIVACY_NOTE =
        "У приложения нет своего сервера. Книги и заметки хранятся только на ваших устройствах и в выбранном вами хранилище."

    const val GDRIVE_FILE_SCOPE_NOTE =
        "Приложение увидит только свою папку MyReader. Книги, загруженные на Google Диск вручную через браузер, не видны."

    const val GDRIVE_LEGACY_MIGRATION_NOTE =
        "Приложение создаст новую папку MyReader/Books и переключит синхронизацию на неё. Старая папка на Google Диске останется нетронутой."

    const val GMS_UNAVAILABLE_NOTE =
        "На этом устройстве недоступны сервисы Google Play. Выберите Яндекс Диск или прямую связь по Wi-Fi."

    const val YANDEX_APP_PASSWORD_NOTE =
        "Откройте Яндекс ID → Безопасность → Пароли приложений → нажмите «+» напротив пункта «Файлы», задайте название (например, «Источник») и скопируйте пароль. Введите логин и этот пароль ниже — данные сохранятся в папке MyReader на Яндекс Диске."

    val TECHNICAL_JARGON_TERMS = listOf(
        "oauth",
        "pkce",
        "webdav",
        "sha-256",
        "sha256",
        "tls",
        "mdns",
    )

    fun step1Options(): List<TransportOptionUi> = listOf(
        TransportOptionUi(
            id = SyncProfileStore.TRANSPORT_YANDEX,
            title = "Яндекс Диск",
            subtitle = "Рекомендуется в России: работает без VPN, 5 ГБ бесплатно",
            badge = "Рекомендуем",
            enabled = true,
        ),
        TransportOptionUi(
            id = SyncProfileStore.TRANSPORT_GDRIVE,
            title = "Google Drive",
            subtitle = "Приложение увидит только свою папку MyReader",
            enabled = true,
        ),
        TransportOptionUi(
            id = SyncProfileStore.TRANSPORT_DIRECT,
            title = "Прямая связь по Wi-Fi",
            subtitle = "Без облака и аккаунтов: компьютер и телефон в одной домашней сети",
            badge = "",
            enabled = true,
        ),
    )

    fun resolveInitialStep(profile: SyncProfile?, isConnected: Boolean): WizardStep {
        val active = profile?.activeTransport?.trim().orEmpty()
        if (active.isEmpty()) return WizardStep.CHOOSE_TRANSPORT
        return if (isConnected) WizardStep.MANAGE else WizardStep.CONNECT
    }

    fun createInitialState(profile: SyncProfile?, isConnected: Boolean): SyncWizardUiState {
        val active = profile?.activeTransport?.trim().orEmpty()
        return SyncWizardUiState(
            step = resolveInitialStep(profile, isConnected),
            selectedTransport = active.ifEmpty { SyncProfileStore.TRANSPORT_YANDEX },
            syncMetadata = profile?.syncMetadata ?: true,
            syncBookFiles = profile?.syncBookFiles ?: true,
            wifiOnlyForBooks = if (active.isEmpty()) true else profile?.wifiOnlyForBooks ?: true,
        )
    }

    fun selectTransport(state: SyncWizardUiState, transportId: String): SyncWizardUiState {
        if (transportId.isBlank()) {
            return state
        }
        return state.copy(
            step = WizardStep.CONNECT,
            selectedTransport = transportId,
            changeConfirmOpen = false,
            probeOutcome = null,
            error = null,
        )
    }

    fun applyProbeOutcome(state: SyncWizardUiState, outcome: ProbeOutcome): SyncWizardUiState {
        if (outcome.ok) {
            return state.copy(
                step = WizardStep.PROBE_AND_OPTIONS,
                probeBusy = false,
                probeOutcome = outcome,
                error = null,
            )
        }
        val mapped = mapSyncError(
            rawError = outcome.errorCode.ifBlank { outcome.errorMessage },
            transportId = outcome.transportId.ifBlank { state.selectedTransport },
        )
        return state.copy(
            probeBusy = false,
            probeOutcome = outcome,
            error = mapped,
        )
    }

    fun requestChangeTransport(state: SyncWizardUiState): SyncWizardUiState =
        state.copy(changeConfirmOpen = true, error = null)

    fun cancelChangeTransport(state: SyncWizardUiState): SyncWizardUiState =
        state.copy(changeConfirmOpen = false)

    fun confirmChangeTransport(state: SyncWizardUiState): SyncWizardUiState =
        state.copy(
            step = WizardStep.CHOOSE_TRANSPORT,
            changeConfirmOpen = false,
            probeOutcome = null,
            error = null,
        )

    fun mapThrowable(err: Throwable?, transportId: String = ""): SyncUiError {
        val code = classifyThrowable(err)
        return mapSyncError(code.ifBlank { err?.message.orEmpty() }, transportId)
    }

    fun classifyThrowable(err: Throwable?): String = when (err) {
        null -> ""
        is TransportException.Unauthorized,
        is DriveNeedsReconnectException,
        is DriveNotConnectedException,
        -> "unauthorized"
        is TransportException.Forbidden -> "forbidden"
        is TransportException.RateLimited -> "rate_limited"
        is TransportException.QuotaExceeded -> "quota_exceeded"
        is TransportException.Offline -> "offline"
        is TransportException.Conflict -> "conflict"
        is TransportException.NotFound -> "not_found"
        is TransportException.InvalidPath -> "invalid_path"
        is DriveApiException -> when (err.statusCode) {
            401 -> "unauthorized"
            403 -> "forbidden"
            429 -> "rate_limited"
            507 -> "quota_exceeded"
            else -> ""
        }
        else -> ""
    }

    fun mapSyncError(rawError: String, transportId: String = ""): SyncUiError {
        val lower = rawError.lowercase(Locale.ROOT).trim()
        val code = classifyRaw(lower)
        val isDirect = transportId == SyncProfileStore.TRANSPORT_DIRECT

        return when (code) {
            "unauthorized" -> SyncUiError(
                code = code,
                message = "Вход устарел, нужно авторизоваться заново",
                actionLabel = "Войти снова",
                action = SyncErrorAction.REAUTH,
            )
            "forbidden" -> SyncUiError(
                code = code,
                message = "Нет доступа к папке хранилища",
                actionLabel = "Войти снова",
                action = SyncErrorAction.REAUTH,
            )
            "rate_limited" -> SyncUiError(
                code = code,
                message = "Сервис просит немного подождать, повторим автоматически",
                actionLabel = "Повторить",
                action = SyncErrorAction.RETRY,
            )
            "quota_exceeded" -> SyncUiError(
                code = code,
                message = "В хранилище закончилось свободное место",
                actionLabel = "Открыть диск",
                action = SyncErrorAction.OPEN_DISK,
            )
            "offline" -> if (isDirect) {
                SyncUiError(
                    code = code,
                    message = "Компьютер не найден в домашней сети",
                    actionLabel = "Проверить Wi-Fi",
                    action = SyncErrorAction.CHECK_WIFI,
                )
            } else {
                SyncUiError(
                    code = code,
                    message = "Нет подключения к интернету",
                    actionLabel = "Повторить",
                    action = SyncErrorAction.RETRY,
                )
            }
            else -> SyncUiError(
                code = "unknown",
                message = "Не удалось связаться с хранилищем. Попробуйте ещё раз.",
                actionLabel = "Повторить",
                action = SyncErrorAction.RETRY,
            )
        }
    }

    private fun classifyRaw(lower: String): String {
        if (lower.isEmpty()) return "unknown"
        return when {
            lower == "unauthorized" ||
                lower.contains("transport: unauthorized") ||
                lower.contains("401") ||
                lower.contains("expired_token") ||
                lower.contains("invalid_grant") ||
                lower.contains("не авториз") ||
                lower.contains("требуется вход") ||
                lower.contains("переподключ") -> "unauthorized"
            lower == "forbidden" ||
                lower.contains("transport: forbidden") ||
                lower.contains("403") ||
                lower.contains("access_denied") ||
                lower.contains("нет доступа") -> "forbidden"
            lower == "rate_limited" ||
                lower.contains("transport: rate limited") ||
                lower.contains("429") ||
                lower.contains("too many requests") -> "rate_limited"
            lower == "quota_exceeded" ||
                lower.contains("transport: quota exceeded") ||
                lower.contains("507") ||
                lower.contains("insufficient storage") ||
                lower.contains("недостаточно места") ||
                lower.contains("закончилось") -> "quota_exceeded"
            lower == "offline" ||
                lower.contains("transport: offline") ||
                lower.contains("no such host") ||
                lower.contains("connection refused") ||
                lower.contains("timed out") ||
                lower.contains("timeout") ||
                lower.contains("network") ||
                lower.contains("интернет") -> "offline"
            else -> "unknown"
        }
    }

    fun formatFreeSpace(bytes: Long): String {
        if (bytes < 0L) return ""
        val gb = bytes / (1024.0 * 1024.0 * 1024.0)
        if (gb >= 10.0) return "${Math.round(gb)} ГБ"
        if (gb >= 1.0) return String.format(Locale.US, "%.1f ГБ", gb).replace('.', ',')
        val mb = bytes / (1024.0 * 1024.0)
        if (mb >= 1.0) return "${Math.round(mb)} МБ"
        val kb = bytes / 1024.0
        if (kb >= 1.0) return "${Math.round(kb)} КБ"
        return "$bytes Б"
    }

    fun containsTechnicalJargon(text: String): Boolean {
        val lower = text.lowercase(Locale.ROOT)
        return TECHNICAL_JARGON_TERMS.any { lower.contains(it) }
    }
}
