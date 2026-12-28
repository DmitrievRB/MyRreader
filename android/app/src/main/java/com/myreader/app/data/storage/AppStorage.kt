package com.myreader.app.data.storage

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.Environment
import androidx.core.content.ContextCompat
import java.io.File
import java.io.FileOutputStream
import java.io.OutputStream
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.util.Locale

/**
 * Manages the local file hierarchy for books, covers, custom fonts, .po backups,
 * and transient per-book media cache.
 *
 * When external storage permission is granted, stores library files in the public
 * `Books/MyReader/` directory so books survive app reinstalls.
 */
class AppStorage(
    rootDir: File,
    val cacheRootDir: File,
    usingSharedBooks: Boolean = false,
    privateFilesDir: File = rootDir,
) {
    @Volatile
    var rootDir: File = rootDir
        private set

    val privateFilesDir: File = privateFilesDir

    @Volatile
    var isUsingSharedBooks: Boolean = usingSharedBooks
        private set

    val booksDir: File
        get() = File(rootDir, "books")
    val coversDir: File
        get() = File(privateFilesDir, "covers")
    val legacyCoversDir: File
        get() = File(rootDir, "covers")
    val fontsDir: File
        get() = File(rootDir, "fonts")
    val poBackupsDir: File
        get() = File(rootDir, "po_backups")
    val backgroundsDir: File
        get() = File(rootDir, "backgrounds")
    val layersDir: File
        get() = File(rootDir, "layers")
    val mediaCacheDir: File
        get() = File(cacheRootDir, "book_media")

    val displayRootPath: String
        get() = if (isUsingSharedBooks) "Books/MyReader" else rootDir.absolutePath

    val allDirectories: List<File>
        get() = listOf(rootDir, booksDir, coversDir, fontsDir, poBackupsDir, backgroundsDir, layersDir, mediaCacheDir)

    fun ensureDirectories(migrateLegacyCovers: Boolean = true): Boolean {
        val ok = allDirectories.all { dir ->
            dir.exists() || dir.mkdirs()
        }
        ensureNoMediaInBackgrounds()
        if (migrateLegacyCovers) {
            migrateLegacyCoversToPrivateDir()
        }
        return ok
    }

    fun hasSeparateLegacyCoversDir(): Boolean {
        val legacy = runCatching { legacyCoversDir.canonicalFile }.getOrElse { legacyCoversDir.absoluteFile }
        val current = runCatching { coversDir.canonicalFile }.getOrElse { coversDir.absoluteFile }
        return legacy.path != current.path
    }

    fun ensureNoMediaInBackgrounds() {
        val dir = backgroundsDir
        if (!dir.exists() || !dir.isDirectory) return
        val noMedia = File(dir, ".nomedia")
        if (!noMedia.exists()) {
            runCatching { noMedia.createNewFile() }
        }
    }

    /**
     * Copies any legacy covers from `<rootDir>/covers/` into private `coversDir`
     * and deletes `<rootDir>/covers/` once all files have been copied safely.
     */
    fun migrateLegacyCoversToPrivateDir(): Boolean {
        if (!hasSeparateLegacyCoversDir()) return true
        val legacy = legacyCoversDir
        if (!legacy.exists()) return true
        val targetDir = coversDir
        if (!targetDir.exists() && !targetDir.mkdirs()) return false
        var allCopied = true
        if (legacy.isDirectory) {
            legacy.listFiles()?.forEach { file ->
                if (file.isFile && !file.name.startsWith(".") && !file.name.endsWith(".tmp")) {
                    val dst = File(targetDir, file.name)
                    if (!dst.exists() || dst.length() == 0L) {
                        val copied = runCatching {
                            writeAtomically(dst) { out ->
                                file.inputStream().use { it.copyTo(out) }
                            }
                        }.isSuccess
                        if (!copied) {
                            allCopied = false
                        }
                    }
                }
            }
        }
        if (allCopied) {
            runCatching { legacy.deleteRecursively() }
        }
        return allCopied
    }

    fun switchToSharedBooksIfAvailable(context: Context): Boolean {
        if (isUsingSharedBooks) return false
        if (!hasSharedBooksAccess(context)) return false
        val shared = sharedBooksRootDir()
        if (!canUseDirectory(shared)) return false

        val oldRoot = rootDir
        if (oldRoot.absolutePath == shared.absolutePath) {
            isUsingSharedBooks = true
            ensureDirectories(migrateLegacyCovers = false)
            return true
        }

        rootDir = shared
        isUsingSharedBooks = true
        ensureDirectories(migrateLegacyCovers = false)

        // Copy existing files from fallback storage into public Books/MyReader/
        listOf("books", "fonts", "po_backups", "backgrounds", "layers").forEach { sub ->
            val srcDir = File(oldRoot, sub)
            val dstDir = File(shared, sub)
            if (srcDir.exists() && srcDir.isDirectory) {
                srcDir.listFiles()?.forEach { file ->
                    if (file.isFile) {
                        val target = File(dstDir, file.name)
                        if (!target.exists()) {
                            runCatching {
                                writeAtomically(target) { out ->
                                    file.inputStream().use { it.copyTo(out) }
                                }
                            }
                        }
                    }
                }
            }
        }
        listOf("gdrive_config.dat", "gdrive_token.dat", "sync_profile.json", "sync_secrets.dat", "app_settings_backup.json").forEach { fileName ->
            val src = File(oldRoot, fileName)
            val dst = File(shared, fileName)
            if (src.isFile && !dst.exists()) {
                runCatching {
                    writeAtomically(dst) { out ->
                        src.inputStream().use { it.copyTo(out) }
                    }
                }
            }
        }
        return true
    }

    fun bookFile(fileName: String): File = File(booksDir, sanitizeFileName(fileName))

    fun coverFile(bookId: Long): File = File(coversDir, "book_$bookId.jpg")

    fun fontFile(fileName: String): File = File(fontsDir, sanitizeFileName(fileName))

    fun poBackupFile(fileName: String): File = File(poBackupsDir, sanitizeFileName(fileName))

    fun backgroundFile(fileName: String): File = File(backgroundsDir, sanitizeFileName(fileName))

    fun layerFile(fileHash: String): File {
        val clean = sanitizeFileName(fileHash.trim().lowercase(Locale.ROOT))
        return File(layersDir, "$clean.layer.json")
    }

    fun bookMediaDir(bookId: Long): File = File(mediaCacheDir, bookId.toString()).apply {
        if (!exists()) mkdirs()
    }

    fun clearMediaCache(bookId: Long? = null): Boolean {
        val target = if (bookId != null) File(mediaCacheDir, bookId.toString()) else mediaCacheDir
        if (!target.exists()) return true
        val deleted = target.deleteRecursively()
        if (bookId == null) {
            mediaCacheDir.mkdirs()
        }
        return deleted
    }

    /**
     * Writes [target] via a sibling `.tmp` file, syncing to disk before replacing.
     */
    fun writeAtomically(target: File, writer: (OutputStream) -> Unit) {
        target.parentFile?.let { parent ->
            if (!parent.exists()) parent.mkdirs()
        }
        val tmpFile = File(target.parentFile, "${target.name}.tmp")
        if (tmpFile.exists()) {
            tmpFile.delete()
        }

        try {
            FileOutputStream(tmpFile).use { fos ->
                writer(fos)
                fos.flush()
                fos.fd.sync()
            }
            try {
                Files.move(
                    tmpFile.toPath(),
                    target.toPath(),
                    StandardCopyOption.REPLACE_EXISTING,
                    StandardCopyOption.ATOMIC_MOVE,
                )
            } catch (_: Exception) {
                Files.move(
                    tmpFile.toPath(),
                    target.toPath(),
                    StandardCopyOption.REPLACE_EXISTING,
                )
            }
        } catch (t: Throwable) {
            tmpFile.delete()
            throw t
        }
    }

    private fun sanitizeFileName(name: String): String {
        return name.trim().ifEmpty { "unnamed" }
            .replace('/', '_')
            .replace('\\', '_')
    }

    companion object {
        fun sharedBooksRootDir(): File {
            return File(Environment.getExternalStoragePublicDirectory("Books"), "MyReader")
        }

        fun hasSharedBooksAccess(context: Context): Boolean {
            return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                Environment.isExternalStorageManager()
            } else {
                ContextCompat.checkSelfPermission(
                    context,
                    Manifest.permission.WRITE_EXTERNAL_STORAGE,
                ) == PackageManager.PERMISSION_GRANTED
            }
        }

        private fun canUseDirectory(dir: File): Boolean {
            return runCatching {
                if (!dir.exists() && !dir.mkdirs()) return@runCatching false
                dir.isDirectory && dir.canWrite()
            }.getOrDefault(false)
        }

        fun fromContext(context: Context): AppStorage {
            if (hasSharedBooksAccess(context)) {
                val shared = sharedBooksRootDir()
                if (canUseDirectory(shared)) {
                    return AppStorage(
                        rootDir = shared,
                        cacheRootDir = context.cacheDir,
                        usingSharedBooks = true,
                        privateFilesDir = context.filesDir,
                    )
                }
            }
            val fallbackBase = context.getExternalFilesDir("Books")
                ?: File(context.filesDir, "books")
            return AppStorage(
                rootDir = File(fallbackBase, "MyReader"),
                cacheRootDir = context.cacheDir,
                usingSharedBooks = false,
                privateFilesDir = context.filesDir,
            )
        }
    }
}
