package com.myreader.app.sync

import com.myreader.app.data.model.QuoteSyncPacket
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.readAllBytes
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.nio.charset.StandardCharsets
import java.util.Locale

data class QuotesSyncResult(
    val quotesPulled: Int = 0,
    val quotesPushed: Int = 0,
    val errors: List<String> = emptyList(),
)

/**
 * Synchronizes event-driven quote, bookmark, and tag packets via `<booksRoot>/.myreader_quotes/`
 * using an abstract [SyncTransport].
 */
class QuotesSyncEngine(
    private val transport: SyncTransport,
    private val libraryRepository: LibraryRepository,
    private val quotesRepository: QuotesRepository,
    private val booksRoot: String = "",
    private val isConnected: () -> Boolean = { true },
    private val json: Json = syncJson,
    private val deviceIdOverride: String? = null,
    private val booksRootProvider: () -> String = { booksRoot },
) {
    suspend fun syncQuotes(): QuotesSyncResult {
        if (!isConnected()) {
            return QuotesSyncResult()
        }

        quotesRepository.relinkOrphanQuotesAndAnchors()
        if (transport.id.isNotBlank()) {
            quotesRepository.ensureBookmarksSeededForTransport(transport.id)
        }

        val localDeviceId = deviceIdOverride?.trim()?.takeIf { it.isNotEmpty() }
            ?: libraryRepository.getOrCreateQuoteDeviceId("android")

        val initialQueue = quotesRepository.getPendingSyncQueue()
        val errors = mutableListOf<String>()

        val quotesDir = TransportPath.joinPath(booksRootProvider(), QUOTES_SUBFOLDER_NAME)
        val processedDir = TransportPath.joinPath(quotesDir, PROCESSED_SUBFOLDER_NAME)

        val children = try {
            resolveQuotesChildren(quotesDir, createIfMissing = initialQueue.isNotEmpty())
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            errors.add("папка цитат ($QUOTES_SUBFOLDER_NAME): ${err.message}")
            libraryRepository.logSyncEvent(
                message = "Не удалось открыть $QUOTES_SUBFOLDER_NAME: ${err.message}",
                level = "warn",
                kind = "quotes",
            )
            return QuotesSyncResult(errors = errors)
        } ?: return QuotesSyncResult()

        data class DownloadedPacket(
            val file: RemoteFile,
            val raw: ByteArray,
            val pkt: QuoteSyncPacket,
        )

        var pulled = 0

        // One-time history recovery from `<booksRoot>/.myreader_quotes/processed/*.json`
        // when the local `quotes` table is completely empty (e.g. fresh install / reinstall
        // or switching to a new transport backend).
        val totalQuotesCount = quotesRepository.getTotalQuotesCount()
        val recoveredKey = transportRecoveredKey(transport.id)
        val alreadyRecovered = libraryRepository.getSettingValue(recoveredKey) == "1"
        if (totalQuotesCount == 0 && !alreadyRecovered) {
            val (recoveredCount, recoveryErrors) = recoverFromProcessed(processedDir, recoveredKey)
            pulled += recoveredCount
            errors.addAll(recoveryErrors)
        }

        val foreignPackets = mutableListOf<DownloadedPacket>()

        for (ch in children) {
            val dp = downloadPacket(ch, errors) ?: continue
            if (dp.pkt.deviceId.trim().equals(localDeviceId, ignoreCase = true)) {
                continue
            }
            foreignPackets.add(DownloadedPacket(file = dp.file, raw = dp.raw, pkt = dp.pkt))
        }

        foreignPackets.sortWith(compareBy<DownloadedPacket> { it.pkt.timestampMs }.thenBy { it.file.name })

        for (dp in foreignPackets) {
            val applied = try {
                quotesRepository.applyIncomingQuoteSyncPacket(dp.pkt)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("применение ${dp.file.name}: ${err.message}")
                libraryRepository.logSyncEvent(
                    message = "Ошибка применения пакета ${dp.file.name}: ${err.message}",
                    level = "warn",
                    kind = "quotes",
                )
                continue
            }
            if (applied) pulled++

            try {
                archivePacket(processedDir, dp.file, dp.raw)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("архивация ${dp.file.name}: ${err.message}")
            }
        }

        val pendingQueue = quotesRepository.getPendingSyncQueue()
        var pushed = 0
        if (pendingQueue.isNotEmpty()) {
            try {
                transport.ensureDir(quotesDir)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("создание $QUOTES_SUBFOLDER_NAME: ${err.message}")
                return QuotesSyncResult(quotesPulled = pulled, quotesPushed = 0, errors = errors)
            }
        }
        for (item in pendingQueue) {
            val pkt = quotesRepository.buildPacketForQueueItem(item, localDeviceId)
            if (pkt == null) {
                quotesRepository.deleteSyncQueueItem(item.id)
                continue
            }
            val payload = json.encodeToString(QuoteSyncPacket.serializer(), pkt)
                .toByteArray(StandardCharsets.UTF_8)
            val fileName = packetFilename(pkt.entityType, pkt.entityUuid)
            val targetPath = TransportPath.joinPath(quotesDir, fileName)

            val uploadResult = runCatching {
                transport.putBytes(targetPath, payload)
            }

            uploadResult.onSuccess {
                quotesRepository.markQueueItemProcessed(item, pkt.timestampMs, pkt.action == "delete")
                pushed++
            }.onFailure { err ->
                if (err is CancellationException) throw err
                quotesRepository.markQueueItemFailed(item.id, err.message.orEmpty())
                errors.add("выгрузка $fileName: ${err.message}")
            }
        }

        if (pulled > 0 || pushed > 0) {
            libraryRepository.logSyncEvent(
                message = "Цитаты и закладки: ↙$pulled получено, ↗$pushed отправлено",
                level = "info",
                kind = "quotes",
            )
        }

        return QuotesSyncResult(
            quotesPulled = pulled,
            quotesPushed = pushed,
            errors = errors,
        )
    }

    private data class ParsedPacketFile(
        val file: RemoteFile,
        val raw: ByteArray,
        val pkt: QuoteSyncPacket,
    )

    private suspend fun downloadPacket(
        file: RemoteFile,
        errors: MutableList<String>,
    ): ParsedPacketFile? {
        if (file.isDir) return null
        val lowerName = file.name.trim().lowercase(Locale.ROOT)
        if (!lowerName.endsWith(".json")) return null

        val raw = try {
            transport.readAllBytes(file.path, MAX_QUOTE_PACKET_BYTES).first
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            errors.add("скачивание пакета ${file.name}: ${err.message}")
            return null
        }
        val text = stripBom(String(raw, StandardCharsets.UTF_8))
        val pkt = try {
            json.decodeFromString(QuoteSyncPacket.serializer(), text)
        } catch (err: Throwable) {
            errors.add("разбор пакета ${file.name}: ${err.message}")
            return null
        }
        if (pkt.entityUuid.isBlank() || pkt.entityType.isBlank()) return null
        return ParsedPacketFile(file = file, raw = raw, pkt = pkt)
    }

    /**
     * Read-only recovery of archived JSON packets from `<booksRoot>/.myreader_quotes/processed/`.
     * Never deletes or moves files inside `processed/`.
     */
    private suspend fun recoverFromProcessed(
        processedDir: String,
        recoveredKey: String,
    ): Pair<Int, List<String>> {
        val recoveryErrors = mutableListOf<String>()
        val archivedFiles = try {
            transport.list(processedDir)
        } catch (_: TransportException.NotFound) {
            return 0 to emptyList()
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            recoveryErrors.add("архив цитат ($PROCESSED_SUBFOLDER_NAME): ${err.message}")
            return 0 to recoveryErrors
        }

        val packets = mutableListOf<ParsedPacketFile>()
        for (ch in archivedFiles) {
            downloadPacket(ch, recoveryErrors)?.let { packets.add(it) }
        }
        if (packets.isEmpty()) {
            return 0 to recoveryErrors
        }

        packets.sortWith(compareBy<ParsedPacketFile> { it.pkt.timestampMs }.thenBy { it.file.name })

        var appliedCount = 0
        for (dp in packets) {
            val applied = try {
                quotesRepository.applyIncomingQuoteSyncPacket(dp.pkt)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                recoveryErrors.add("восстановление ${dp.file.name}: ${err.message}")
                continue
            }
            if (applied) appliedCount++
        }

        quotesRepository.relinkOrphanQuotesAndAnchors()

        if (recoveryErrors.isEmpty()) {
            libraryRepository.saveSettingValue(recoveredKey, "1")
            if (recoveredKey != KEY_QUOTES_PROCESSED_RECOVERED) {
                libraryRepository.saveSettingValue(KEY_QUOTES_PROCESSED_RECOVERED, "1")
            }
        }
        return appliedCount to recoveryErrors
    }

    private suspend fun resolveQuotesChildren(
        quotesDir: String,
        createIfMissing: Boolean,
    ): List<RemoteFile>? {
        return try {
            transport.list(quotesDir)
        } catch (_: TransportException.NotFound) {
            if (!createIfMissing) return null
            transport.ensureDir(quotesDir)
            emptyList()
        }
    }

    private suspend fun archivePacket(
        processedDir: String,
        file: RemoteFile,
        raw: ByteArray,
    ) {
        val dstPath = TransportPath.joinPath(processedDir, file.name)
        val moved = try {
            transport.ensureDir(processedDir)
            transport.move(file.path, dstPath)
            true
        } catch (ce: CancellationException) {
            throw ce
        } catch (_: Throwable) {
            false
        }
        if (moved) return
        transport.ensureDir(processedDir)
        transport.putBytes(dstPath, raw)
        transport.delete(file.path)
    }

    private fun packetFilename(entityType: String, entityUuid: String): String {
        val clean = entityUuid.trim().replace(Regex("[/\\\\:*?\"<>|]"), "_")
        return if (entityType.trim().equals("tag", ignoreCase = true)) {
            "tag_$clean.json"
        } else {
            "quote_$clean.json"
        }
    }

    private fun stripBom(s: String): String =
        if (s.startsWith("\uFEFF")) s.substring(1) else s

    companion object {
        const val QUOTES_SUBFOLDER_NAME = ".myreader_quotes"
        const val PROCESSED_SUBFOLDER_NAME = "processed"
        const val KEY_QUOTES_PROCESSED_RECOVERED = "quotes_processed_recovered_v1"
        const val MAX_QUOTE_PACKET_BYTES = 2L * 1024L * 1024L

        fun transportRecoveredKey(transportId: String): String {
            val clean = transportId.trim()
            return if (clean.isEmpty()) KEY_QUOTES_PROCESSED_RECOVERED
            else "${KEY_QUOTES_PROCESSED_RECOVERED}_$clean"
        }

        val syncJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            prettyPrint = true
        }
    }
}
