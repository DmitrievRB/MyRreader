package com.myreader.app.sync

import com.myreader.app.data.db.BookLayerEntity
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.LanguageConstants
import com.myreader.app.data.model.LayerFileMetadata
import com.myreader.app.data.model.VocabEventRecord
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.VocabSyncPacket
import com.myreader.app.data.model.normalizeFileHash
import com.myreader.app.data.model.normalizeVocabLemma
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.RemoteStateStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.readAllBytes
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.util.Locale
import java.util.UUID

data class LanguageSyncResult(
    val layersPulled: Int = 0,
    val vocabPulled: Int = 0,
    val vocabPushed: Int = 0,
    val errors: List<String> = emptyList(),
)

/**
 * Synchronizes English-in-Context sidecar layers (heavy contour, read-only from
 * `<booksRoot>/.myreader_layers/`) and append-only vocabulary event batches (fast contour,
 * `<booksRoot>/.myreader_vocab/vocab_<UUID>.json` + `processed/`) over [SyncTransport].
 */
class LanguageSyncEngine(
    private val transport: SyncTransport,
    private val libraryRepository: LibraryRepository,
    private val languageRepository: LanguageRepository,
    private val storage: AppStorage,
    private val booksRoot: String = "",
    private val isConnected: () -> Boolean = { true },
    private val remoteStateStore: RemoteStateStore? = null,
    private val json: Json = syncJson,
    private val deviceIdOverride: String? = null,
    private val booksRootProvider: () -> String = { booksRoot },
) {
    suspend fun syncLanguage(includeLayers: Boolean = true): LanguageSyncResult {
        if (!isConnected()) {
            return LanguageSyncResult()
        }

        languageRepository.relinkOrphanBookLayers()

        val errors = mutableListOf<String>()
        val layersPulled = if (includeLayers) {
            val (pulled, layerErrors) = syncLayersReadOnly()
            errors.addAll(layerErrors)
            pulled
        } else {
            0
        }

        val (vocabPulled, vocabPushed, vocabErrors) = syncVocab()
        errors.addAll(vocabErrors)

        if (layersPulled > 0 || vocabPulled > 0 || vocabPushed > 0) {
            libraryRepository.logSyncEvent(
                message = "Языковой слой: слои ↙$layersPulled, словарь ↙$vocabPulled ↗$vocabPushed",
                level = "info",
                kind = "language",
            )
        }

        return LanguageSyncResult(
            layersPulled = layersPulled,
            vocabPulled = vocabPulled,
            vocabPushed = vocabPushed,
            errors = errors,
        )
    }

    /**
     * Read-only pull of `<file_hash>.layer.json` files from `<booksRoot>/.myreader_layers/`.
     * Android never creates `.myreader_layers/` and never uploads/modifies layer files.
     * Layers with `format == "epub"` are saved as deferred (`bookId = null`) without attempting to link or open.
     */
    private suspend fun syncLayersReadOnly(): Pair<Int, List<String>> {
        val errors = mutableListOf<String>()
        val layersDir = TransportPath.joinPath(booksRootProvider(), LAYERS_SUBFOLDER_NAME)
        val children = try {
            resolveSubfolder(layersDir, createIfMissing = false)
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            errors.add("папка слоёв ($LAYERS_SUBFOLDER_NAME): ${err.message}")
            libraryRepository.logSyncEvent(
                message = "Не удалось открыть $LAYERS_SUBFOLDER_NAME: ${err.message}",
                level = "warn",
                kind = "language",
            )
            return 0 to errors
        } ?: return 0 to errors

        val localByHash = languageRepository.getAllBookLayers()
            .filter { it.fileHash.isNotBlank() }
            .associateBy { normalizeFileHash(it.fileHash) }
            .toMutableMap()

        var pulled = 0
        for (ch in children) {
            if (ch.isDir) continue
            val lowerName = ch.name.trim().lowercase(Locale.ROOT)
            if (!lowerName.endsWith(".layer.json")) continue

            val hashFromName = lowerName.removeSuffix(".layer.json")
            val existingByName = localByHash[hashFromName]
            val remoteId = remoteStateStore?.getProviderId(transport.id, ch.path) ?: ch.path
            if (existingByName != null && isLocalLayerUpToDate(existingByName, ch, remoteId)) {
                continue
            }

            val raw = try {
                transport.readAllBytes(ch.path, MAX_LAYER_FILE_BYTES).first
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("скачивание слоя ${ch.name}: ${err.message}")
                continue
            }

            val trimmedBytes = stripBomBytes(raw)
            val meta = try {
                parseAndValidateLayerMetadata(trimmedBytes, hashFromName)
            } catch (err: Throwable) {
                errors.add("разбор слоя ${ch.name}: ${err.message}")
                libraryRepository.logSyncEvent(
                    message = "Некорректный слой ${ch.name}: ${err.message}",
                    level = "warn",
                    kind = "language",
                )
                continue
            }

            val normHash = normalizeFileHash(meta.book.fileHash)
            val existing = localByHash[normHash]
            val targetFile = storage.layerFile(normHash)
            try {
                storage.writeAtomically(targetFile) { out -> out.write(trimmedBytes) }
            } catch (err: Throwable) {
                errors.add("сохранение слоя ${ch.name}: ${err.message}")
                continue
            }

            val format = meta.book.format.trim().lowercase(Locale.ROOT)
            val isEpub = format == "epub"
            val now = System.currentTimeMillis()
            val saved = try {
                languageRepository.upsertBookLayer(
                    BookLayerEntity(
                        id = existing?.id ?: 0L,
                        // EPUB layers remain deferred on Android without linking or opening.
                        bookId = if (isEpub) null else existing?.bookId,
                        layerId = meta.layerId.trim(),
                        schemaVersion = meta.schemaVersion,
                        status = BookLayerStatus.READY,
                        fileHash = normHash,
                        fileMd5 = normalizeFileHash(meta.book.fileMd5),
                        filename = meta.book.filename.trim(),
                        format = format,
                        localPath = targetFile.absolutePath,
                        driveFileId = remoteId,
                        generatorEngine = meta.generator.engine.trim(),
                        generatorModel = meta.generator.model.trim(),
                        entriesCount = meta.entries.size,
                        errorMessage = "",
                        createdAt = existing?.createdAt ?: now,
                        updatedAt = now,
                    )
                )
            } catch (err: Throwable) {
                errors.add("регистрация слоя ${ch.name}: ${err.message}")
                continue
            }

            remoteStateStore?.upsertRemoteFile(transport.id, ch, providerIdOverride = remoteId)
            localByHash[normHash] = saved
            pulled++
        }

        if (pulled > 0) {
            languageRepository.relinkOrphanBookLayers()
        }
        return pulled to errors
    }

    private fun isLocalLayerUpToDate(existing: BookLayerEntity, remote: RemoteFile, remoteId: String): Boolean {
        if (existing.status != BookLayerStatus.READY) return false
        val localFile = existing.localPath.takeIf { it.isNotBlank() }?.let(::File)?.takeIf { it.isFile }
            ?: storage.layerFile(existing.fileHash).takeIf { it.isFile }
            ?: return false
        if (remote.md5.isNotBlank()) {
            val localMd5 = runCatching { md5Hex(localFile.readBytes()) }.getOrDefault("")
            return localMd5.equals(remote.md5.trim(), ignoreCase = true)
        }
        return existing.driveFileId == remoteId
    }

    private suspend fun syncVocab(): Triple<Int, Int, List<String>> {
        val localDeviceId = deviceIdOverride?.trim()?.takeIf { it.isNotEmpty() }
            ?: libraryRepository.getOrCreateQuoteDeviceId("android")

        val initialQueue = languageRepository.getPendingVocabSyncQueue()
        val errors = mutableListOf<String>()

        val vocabDir = TransportPath.joinPath(booksRootProvider(), VOCAB_SUBFOLDER_NAME)
        val processedDir = TransportPath.joinPath(vocabDir, PROCESSED_SUBFOLDER_NAME)

        val children = try {
            resolveSubfolder(vocabDir, createIfMissing = initialQueue.isNotEmpty())
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            errors.add("папка словаря ($VOCAB_SUBFOLDER_NAME): ${err.message}")
            libraryRepository.logSyncEvent(
                message = "Не удалось открыть $VOCAB_SUBFOLDER_NAME: ${err.message}",
                level = "warn",
                kind = "language",
            )
            return Triple(0, 0, errors)
        } ?: return Triple(0, 0, errors)

        data class DownloadedVocabPacket(
            val file: RemoteFile,
            val raw: ByteArray,
            val pkt: VocabSyncPacket,
        )
        val foreignPackets = mutableListOf<DownloadedVocabPacket>()

        for (ch in children) {
            if (ch.isDir) continue
            if (!ch.name.trim().lowercase(Locale.ROOT).endsWith(".json")) continue

            val raw = try {
                transport.readAllBytes(ch.path, MAX_VOCAB_PACKET_BYTES).first
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("скачивание пакета словаря ${ch.name}: ${err.message}")
                continue
            }
            val text = stripBom(String(raw, StandardCharsets.UTF_8))
            val pkt = try {
                json.decodeFromString(VocabSyncPacket.serializer(), text)
            } catch (err: Throwable) {
                errors.add("разбор пакета словаря ${ch.name}: ${err.message}")
                continue
            }
            if (pkt.schemaVersion != LanguageConstants.VOCAB_PACKET_SCHEMA_VERSION || pkt.packetUuid.isBlank()) {
                continue
            }
            // Self-echo protection: leave own packets untouched for the peer device.
            if (pkt.deviceId.trim().equals(localDeviceId, ignoreCase = true)) {
                continue
            }
            foreignPackets.add(DownloadedVocabPacket(file = ch, raw = raw, pkt = pkt))
        }

        foreignPackets.sortWith(
            compareBy<DownloadedVocabPacket> { it.pkt.createdAtMs }
                .thenBy { it.pkt.packetUuid }
                .thenBy { it.file.name }
        )

        var pulled = 0
        for (dp in foreignPackets) {
            val applied = try {
                languageRepository.applyIncomingVocabEvents(dp.pkt.events, dp.pkt.deviceId)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("применение пакета словаря ${dp.file.name}: ${err.message}")
                libraryRepository.logSyncEvent(
                    message = "Ошибка применения ${dp.file.name}: ${err.message}",
                    level = "warn",
                    kind = "language",
                )
                continue
            }
            pulled += applied

            try {
                archivePacket(processedDir, dp.file, dp.raw)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                errors.add("архивация пакета словаря ${dp.file.name}: ${err.message}")
            }
        }

        val pendingQueue = languageRepository.getPendingVocabSyncQueue()
        if (pendingQueue.isEmpty()) {
            return Triple(pulled, 0, errors)
        }

        try {
            transport.ensureDir(vocabDir)
        } catch (ce: CancellationException) {
            throw ce
        } catch (err: Throwable) {
            errors.add("создание $VOCAB_SUBFOLDER_NAME: ${err.message}")
            return Triple(pulled, 0, errors)
        }

        data class QueuedEvent(val itemId: Long, val event: VocabEventRecord)
        val ready = mutableListOf<QueuedEvent>()
        for (item in pendingQueue) {
            val ev = runCatching {
                json.decodeFromString(VocabEventRecord.serializer(), item.payloadJson)
            }.getOrNull()
            if (ev == null ||
                ev.eventUuid.isBlank() ||
                normalizeVocabLemma(ev.lemma).isEmpty() ||
                !VocabEventType.isValid(ev.type.trim())
            ) {
                errors.add("некорректный элемент очереди словаря ${item.eventUuid}")
                languageRepository.deleteVocabSyncQueueItem(item.id)
                continue
            }
            ready.add(
                QueuedEvent(
                    itemId = item.id,
                    event = ev.copy(
                        eventUuid = ev.eventUuid.trim(),
                        entityUuid = ev.entityUuid.trim(),
                        lemma = normalizeVocabLemma(ev.lemma),
                        bookFileHash = normalizeFileHash(ev.bookFileHash),
                        bookFileMd5 = normalizeFileHash(ev.bookFileMd5),
                        entryId = ev.entryId.trim(),
                        type = ev.type.trim(),
                        deviceId = "", // packet-level deviceId identifies sender per TZ 6.2
                    )
                )
            )
        }

        var pushed = 0
        for (chunk in ready.chunked(VOCAB_BATCH_CHUNK_SIZE)) {
            val sortedEvents = chunk.map { it.event }
                .sortedWith(compareBy<VocabEventRecord> { it.timestampMs }.thenBy { it.eventUuid })
            val pktUuid = UUID.randomUUID().toString()
            val pkt = VocabSyncPacket(
                schemaVersion = LanguageConstants.VOCAB_PACKET_SCHEMA_VERSION,
                packetUuid = pktUuid,
                deviceId = localDeviceId,
                createdAtMs = System.currentTimeMillis(),
                events = sortedEvents,
            )
            val payload = json.encodeToString(VocabSyncPacket.serializer(), pkt)
                .toByteArray(StandardCharsets.UTF_8)
            val fileName = "vocab_${sanitizeFilename(pktUuid)}.json"
            val targetPath = TransportPath.joinPath(vocabDir, fileName)

            val uploadRes = runCatching {
                transport.putBytes(targetPath, payload)
            }
            uploadRes.onSuccess {
                for (qe in chunk) {
                    languageRepository.deleteVocabSyncQueueItem(qe.itemId)
                    pushed++
                }
            }.onFailure { err ->
                if (err is CancellationException) throw err
                for (qe in chunk) {
                    languageRepository.markVocabSyncQueueItemFailed(qe.itemId, err.message.orEmpty())
                }
                errors.add("выгрузка $fileName: ${err.message}")
            }
        }

        return Triple(pulled, pushed, errors)
    }

    private suspend fun resolveSubfolder(
        dirPath: String,
        createIfMissing: Boolean,
    ): List<RemoteFile>? {
        return try {
            transport.list(dirPath)
        } catch (_: TransportException.NotFound) {
            if (!createIfMissing) return null
            transport.ensureDir(dirPath)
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

    private fun parseAndValidateLayerMetadata(trimmedBytes: ByteArray, expectedHashFromName: String): LayerFileMetadata {
        val text = String(trimmedBytes, StandardCharsets.UTF_8)
        val meta = json.decodeFromString(LayerFileMetadata.serializer(), text)
        if (meta.schemaVersion != LanguageConstants.BOOK_LAYER_SCHEMA_VERSION) {
            error("неподдерживаемая schemaVersion=${meta.schemaVersion}")
        }
        val normHash = normalizeFileHash(meta.book.fileHash)
        if (normHash.isEmpty()) {
            error("пустой book.fileHash")
        }
        if (isHexSha256(expectedHashFromName) && !normHash.equals(expectedHashFromName, ignoreCase = true)) {
            error("несовпадение fileHash: имя=$expectedHashFromName, тело=$normHash")
        }
        return meta
    }

    private fun isHexSha256(s: String): Boolean {
        if (s.length != 64) return false
        for (ch in s) {
            if (ch !in '0'..'9' && ch !in 'a'..'f' && ch !in 'A'..'F') return false
        }
        return true
    }

    private fun md5Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("MD5").digest(bytes)
        val sb = StringBuilder(digest.size * 2)
        for (b in digest) {
            sb.append(String.format(Locale.ROOT, "%02x", b))
        }
        return sb.toString()
    }

    private fun sanitizeFilename(name: String): String =
        name.trim().replace(Regex("[/\\\\:*?\"<>|]"), "_")

    private fun stripBom(s: String): String =
        if (s.startsWith("\uFEFF")) s.substring(1) else s

    private fun stripBomBytes(bytes: ByteArray): ByteArray =
        if (bytes.size >= 3 && bytes[0] == 0xEF.toByte() && bytes[1] == 0xBB.toByte() && bytes[2] == 0xBF.toByte()) {
            bytes.copyOfRange(3, bytes.size)
        } else {
            bytes
        }

    companion object {
        const val LAYERS_SUBFOLDER_NAME = ".myreader_layers"
        const val VOCAB_SUBFOLDER_NAME = ".myreader_vocab"
        const val PROCESSED_SUBFOLDER_NAME = "processed"
        const val MAX_LAYER_FILE_BYTES = 16L * 1024L * 1024L
        const val MAX_VOCAB_PACKET_BYTES = 4L * 1024L * 1024L
        private const val VOCAB_BATCH_CHUNK_SIZE = 200

        val syncJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            prettyPrint = true
        }
    }
}
