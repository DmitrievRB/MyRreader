package com.myreader.app.parser

import java.io.File
import java.io.InputStream
import java.security.MessageDigest

data class FileHashes(
    val sha256: String,
    val md5: String,
)

object FileHasher {

    private const val BUFFER_SIZE = 64 * 1024

    fun compute(file: File): FileHashes {
        return file.inputStream().buffered(BUFFER_SIZE).use { compute(it) }
    }

    fun compute(stream: InputStream): FileHashes {
        val sha256Digest = MessageDigest.getInstance("SHA-256")
        val md5Digest = MessageDigest.getInstance("MD5")
        val buffer = ByteArray(BUFFER_SIZE)

        while (true) {
            val read = stream.read(buffer)
            if (read <= 0) break
            sha256Digest.update(buffer, 0, read)
            md5Digest.update(buffer, 0, read)
        }

        return FileHashes(
            sha256 = sha256Digest.digest().toHex(),
            md5 = md5Digest.digest().toHex(),
        )
    }

    fun detectFormat(fileName: String): String {
        val lower = fileName.lowercase()
        return when {
            lower.endsWith(".fb2.zip") -> "fb2.zip"
            lower.endsWith(".fb2") -> "fb2"
            lower.endsWith(".epub") -> "epub"
            else -> throw IllegalArgumentException("Unsupported book format: $fileName")
        }
    }

    private fun ByteArray.toHex(): String {
        val hexChars = CharArray(size * 2)
        val digits = "0123456789abcdef"
        for (i in indices) {
            val v = this[i].toInt() and 0xFF
            hexChars[i * 2] = digits[v ushr 4]
            hexChars[i * 2 + 1] = digits[v and 0x0F]
        }
        return String(hexChars)
    }
}
