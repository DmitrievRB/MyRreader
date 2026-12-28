package com.myreader.app.library

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.parser.AssetInfo
import com.myreader.app.parser.BookParser
import com.myreader.app.parser.FileHasher
import com.myreader.app.reader.CustomFontInfo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.URLEncoder
import java.nio.charset.StandardCharsets

class BookImporter(
    private val storage: AppStorage,
    private val repository: LibraryRepository,
    private val quotesRepository: QuotesRepository? = null,
    private val languageRepository: LanguageRepository? = null,
) {
    private val scanMutex = Mutex()

    suspend fun importBookFromUri(context: Context, uri: Uri): Long = withContext(Dispatchers.IO) {
        scanMutex.withLock {
            val rawName = resolveDisplayName(context, uri)
            val mimeType = runCatching { context.contentResolver.getType(uri) }.getOrNull()
            val fileName = normalizeImportFileName(rawName, mimeType)
            val tempFile = File(storage.mediaCacheDir, "import_${System.currentTimeMillis()}_$fileName")
            try {
                storage.writeAtomically(tempFile) { out ->
                    context.contentResolver.openInputStream(uri)?.use { input ->
                        input.copyTo(out)
                    } ?: error("Не удалось открыть выбранный файл")
                }
                importPreparedTempFile(tempFile, fileName)
            } finally {
                tempFile.delete()
            }
        }
    }

    suspend fun importDownloadedBook(sourceFile: File, preferredName: String): Long = withContext(Dispatchers.IO) {
        scanMutex.withLock {
            val fileName = normalizeImportFileName(preferredName)
            importPreparedTempFile(sourceFile, fileName, markOpened = false)
        }
    }

    /**
     * Scans `storage.booksDir` for `.fb2` / `.fb2.zip` / `.epub` files not yet indexed in the database
     * (e.g. after app reinstall when `Books/MyReader/` already contains books).
     */
    suspend fun scanBooksDirectory(): Int = withContext(Dispatchers.IO) {
        scanMutex.withLock {
            storage.ensureNoMediaInBackgrounds()
            val maintenanceDone = repository.getSettingValue(
                LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION
            ) == LIBRARY_MAINTENANCE_VERSION
            val hasLegacyCovers = storage.hasSeparateLegacyCoversDir() && storage.legacyCoversDir.exists()
            if (!maintenanceDone) {
                repository.deduplicateBooks(storage)
            }
            if (!maintenanceDone || hasLegacyCovers) {
                repository.migrateCoversToPrivateStorage(storage)
            }
            val legacyStillExists = storage.hasSeparateLegacyCoversDir() && storage.legacyCoversDir.exists()
            if (!maintenanceDone && !legacyStillExists) {
                repository.saveSettingValue(
                    LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION,
                    LIBRARY_MAINTENANCE_VERSION,
                )
            }

            val dir = storage.booksDir
            if (!dir.exists() || !dir.isDirectory) return@withLock 0
            val files = dir.listFiles { f ->
                if (!f.isFile || f.name.startsWith(".")) return@listFiles false
                val low = f.name.lowercase()
                low.endsWith(".fb2") || low.endsWith(".fb2.zip") || low.endsWith(".epub")
            } ?: return@withLock 0

            val existingPaths = repository.getAllBooks().associateBy { it.filePath }
            var added = 0
            for (file in files) {
                if (existingPaths.containsKey(file.absolutePath)) continue
                runCatching {
                    val format = FileHasher.detectFormat(file.name)
                    val hashes = FileHasher.compute(file)
                    val byHash = repository.findByFileHash(hashes.sha256)
                        ?: repository.findByFileMd5(hashes.md5)
                    if (byHash != null) {
                        if (byHash.filePath != file.absolutePath) {
                            repository.upsertBook(byHash.copy(filePath = file.absolutePath, filename = file.name))
                        }
                    } else {
                        importParsedBook(
                            file = file,
                            fileName = file.name,
                            format = format,
                            sha256 = hashes.sha256,
                            md5 = hashes.md5,
                            markOpened = false,
                        )
                        added++
                    }
                }
            }
            added
        }
    }

    private suspend fun importPreparedTempFile(
        tempFile: File,
        fileName: String,
        markOpened: Boolean = true,
    ): Long {
        val format = FileHasher.detectFormat(fileName)
        val hashes = FileHasher.compute(tempFile)
        val existing = repository.findByFileHash(hashes.sha256)
            ?: repository.findByFileMd5(hashes.md5)
        if (existing != null) {
            val existingFile = existing.filePath.takeIf { it.isNotBlank() }?.let(::File)
            val fileReadable = existingFile != null && existingFile.isFile && existingFile.length() > 0L &&
                runCatching { existingFile.inputStream().use { true } }.getOrDefault(false)
            val coverMissing = existing.coverPath.isBlank() ||
                !File(existing.coverPath).let { it.isFile && it.length() > 0L }
            if (fileReadable && !coverMissing) {
                return existing.id
            }
            if (!fileReadable) {
                val targetFile = uniqueTargetFile(fileName)
                storage.writeAtomically(targetFile) { out ->
                    tempFile.inputStream().use { it.copyTo(out) }
                }
                val restoredCover = if (coverMissing) {
                    val coverAsset = runCatching { BookParser.parseFile(targetFile).coverAsset }.getOrNull()
                    saveResizedCover(existing.id, coverAsset)
                } else {
                    ""
                }
                repository.upsertBook(
                    existing.copy(
                        filePath = targetFile.absolutePath,
                        filename = targetFile.name,
                        fileHash = hashes.sha256,
                        fileMd5 = hashes.md5,
                        coverPath = restoredCover.ifEmpty { existing.coverPath },
                    )
                )
                return existing.id
            }
            val coverAsset = runCatching { BookParser.parseFile(tempFile).coverAsset }.getOrNull()
                ?: runCatching { BookParser.parseFile(existingFile!!).coverAsset }.getOrNull()
            val restoredCover = saveResizedCover(existing.id, coverAsset)
            if (restoredCover.isNotEmpty()) {
                repository.upsertBook(existing.copy(coverPath = restoredCover))
            }
            return existing.id
        }

        val targetFile = uniqueTargetFile(fileName)
        storage.writeAtomically(targetFile) { out ->
            tempFile.inputStream().use { it.copyTo(out) }
        }
        return importParsedBook(targetFile, targetFile.name, format, hashes.sha256, hashes.md5, markOpened)
    }

    suspend fun importFontFromUri(context: Context, uri: Uri): CustomFontInfo = withContext(Dispatchers.IO) {
        val fileName = resolveDisplayName(context, uri) ?: "font_${System.currentTimeMillis()}.ttf"
        val ext = fileName.substringAfterLast('.', "").lowercase()
        val format = when (ext) {
            "ttf" -> "truetype"
            "otf" -> "opentype"
            "woff2" -> "woff2"
            else -> throw IllegalArgumentException("Поддерживаются только шрифты .ttf, .otf и .woff2")
        }
        val target = storage.fontFile(fileName)
        storage.writeAtomically(target) { out ->
            context.contentResolver.openInputStream(uri)?.use { input ->
                input.copyTo(out)
            } ?: error("Не удалось прочитать файл шрифта")
        }
        val baseName = target.nameWithoutExtension
        val encodedName = URLEncoder.encode(target.name, StandardCharsets.UTF_8.name())
            .replace("+", "%20")
        CustomFontInfo(
            name = baseName,
            family = baseName,
            fileName = target.name,
            url = "https://appassets.androidplatform.net/fonts/$encodedName",
            format = format,
        )
    }

    suspend fun ensureSampleBook(): Long = withContext(Dispatchers.IO) {
        scanMutex.withLock {
            val sampleName = "archivist_sample.fb2"
            repository.findByFilename(sampleName)?.let { return@withLock it.id }

            val targetFile = storage.bookFile(sampleName)
            if (!targetFile.exists()) {
                val sampleXml = """
                    <?xml version="1.0" encoding="utf-8"?>
                    <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
                      <description>
                        <title-info>
                          <author><first-name>Иван</first-name><last-name>Архивариус</last-name></author>
                          <book-title>Записки читального зала</book-title>
                          <sequence name="Хроники Кабинета" number="1"/>
                          <lang>ru</lang>
                        </title-info>
                      </description>
                      <body>
                        <section>
                          <title><p>Глава I. Вечерняя лампа</p></title>
                          <p>Старый архивариус сидел в кресле у окна, и пыль танцевала вокруг его седых волос, как миллионы маленьких звёзд.</p>
                          <p>Он бережно открыл страницы старинного фолианта<a l:href="#n1" type="note">[1]</a>, ощущая под пальцами шероховатость плотного пергамента.</p>
                          <p>Тапайте по левому и правому краям экрана для перелистывания или в центр экрана, чтобы открыть панель чтения и настроить внешний вид.</p>
                        </section>
                      </body>
                      <body name="notes">
                        <section id="n1">
                          <title><p>1</p></title>
                          <p>Фолиант — книга большого формата из собрания библиотеки MyReader.</p>
                        </section>
                      </body>
                    </FictionBook>
                """.trimIndent()
                storage.writeAtomically(targetFile) { out ->
                    out.write(sampleXml.toByteArray(StandardCharsets.UTF_8))
                }
            }
            val hashes = FileHasher.compute(targetFile)
            importParsedBook(targetFile, sampleName, "fb2", hashes.sha256, hashes.md5)
        }
    }

    private suspend fun importParsedBook(
        file: File,
        fileName: String,
        format: String,
        sha256: String,
        md5: String,
        markOpened: Boolean = true,
    ): Long {
        val parsed = BookParser.parseFile(file)
        val catalogEntry = CatalogMetadataHelper.findMetaForBook(
            CatalogMetadataHelper.loadLocalCatalog(storage.booksDir),
            fileName,
            parsed.title,
        )
        val tags = catalogEntry?.tags?.takeIf { it.isNotEmpty() }
            ?: CatalogMetadataHelper.buildTagsFromFb2Genres(parsed.genres)
        val description = catalogEntry?.descriptionRu?.takeIf { it.isNotBlank() }
            ?: parsed.annotation
        val now = System.currentTimeMillis()
        val insertedId = repository.upsertBook(
            BookEntity(
                title = parsed.title,
                author = parsed.author,
                series = parsed.series,
                seriesIndex = parsed.seriesIndex,
                format = format,
                filePath = file.absolutePath,
                fileHash = sha256,
                fileMd5 = md5,
                filename = fileName,
                descriptionRu = description,
                tagsRuJson = CatalogMetadataHelper.serializeTagsJson(tags),
                addedAt = now,
                lastOpenedAt = if (markOpened) now else 0L,
            )
        )
        val coverPath = saveResizedCover(insertedId, parsed.coverAsset)
        if (coverPath.isNotEmpty()) {
            repository.getBookById(insertedId)?.let { book ->
                repository.upsertBook(book.copy(coverPath = coverPath))
            }
        }
        runCatching { quotesRepository?.relinkOrphanQuotesAndAnchors() }
        runCatching { languageRepository?.relinkOrphanBookLayers() }
        return insertedId
    }

    suspend fun importBackgroundImageFromUri(context: Context, uri: Uri): String = withContext(Dispatchers.IO) {
        val rawBytes = context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
            ?: error("Не удалось прочитать выбранное изображение")
        if (rawBytes.isEmpty()) error("Выбранный файл пуст")
        val jpegBytes = resizeCoverToJpeg(rawBytes, maxSide = 1920) ?: rawBytes
        val fileName = "bg_${System.currentTimeMillis()}.jpg"
        val target = storage.backgroundFile(fileName)
        storage.writeAtomically(target) { out -> out.write(jpegBytes) }
        "custom:$fileName"
    }

    private fun saveResizedCover(bookId: Long, cover: AssetInfo?): String {
        val rawBytes = cover?.bytes ?: cover?.file?.takeIf { it.exists() }?.readBytes() ?: return ""
        if (rawBytes.isEmpty()) return ""
        val target = storage.coverFile(bookId)
        val jpegBytes = resizeCoverToJpeg(rawBytes, maxSide = 360) ?: rawBytes
        storage.writeAtomically(target) { out -> out.write(jpegBytes) }
        return target.absolutePath
    }

    private fun resizeCoverToJpeg(rawBytes: ByteArray, maxSide: Int): ByteArray? {
        return runCatching {
            val decoded = BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size) ?: return null
            val w = decoded.width
            val h = decoded.height
            if (w <= 0 || h <= 0) {
                decoded.recycle()
                return null
            }
            val scale = minOf(1f, maxSide.toFloat() / maxOf(w, h).toFloat())
            val outBitmap = if (scale < 1f) {
                Bitmap.createScaledBitmap(
                    decoded,
                    (w * scale).toInt().coerceAtLeast(1),
                    (h * scale).toInt().coerceAtLeast(1),
                    true,
                ).also {
                    if (it !== decoded) decoded.recycle()
                }
            } else {
                decoded
            }
            ByteArrayOutputStream().use { baos ->
                outBitmap.compress(Bitmap.CompressFormat.JPEG, 86, baos)
                outBitmap.recycle()
                baos.toByteArray()
            }
        }.getOrNull()
    }

    private fun uniqueTargetFile(preferredName: String): File {
        val candidate = storage.bookFile(preferredName)
        if (!candidate.exists()) return candidate
        val stamp = System.currentTimeMillis()
        val low = preferredName.lowercase()
        val ext = when {
            low.endsWith(".fb2.zip") -> ".fb2.zip"
            low.endsWith(".epub") -> ".epub"
            else -> ".fb2"
        }
        val stem = preferredName.dropLast(ext.length)
        return storage.bookFile("${stem}_$stamp$ext")
    }

    private fun normalizeImportFileName(rawName: String?, mimeType: String? = null): String {
        val cleaned = rawName?.trim().orEmpty()
            .replace('/', '_')
            .replace('\\', '_')
            .replace("..", "_")
            .replace(Regex("[\\u0000-\\u001F\\u007F]"), "")
            .trim()
        val low = cleaned.lowercase()
        if (low.endsWith(".fb2") || low.endsWith(".fb2.zip") || low.endsWith(".epub")) {
            return cleaned
        }
        val isEpubMime = mimeType?.lowercase()?.contains("epub") == true
        val defaultExt = if (isEpubMime) ".epub" else ".fb2"
        return if (cleaned.isEmpty()) "book_${System.currentTimeMillis()}$defaultExt" else "$cleaned$defaultExt"
    }

    private fun resolveDisplayName(context: Context, uri: Uri): String? {
        runCatching {
            context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
                ?.use { cursor ->
                    if (cursor.moveToFirst()) {
                        val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                        if (idx >= 0) return cursor.getString(idx)
                    }
                }
        }
        return uri.lastPathSegment?.substringAfterLast('/')
    }

    companion object {
        const val LIBRARY_MAINTENANCE_VERSION = "1"
    }
}
