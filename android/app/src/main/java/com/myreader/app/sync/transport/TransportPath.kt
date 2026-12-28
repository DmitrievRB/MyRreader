package com.myreader.app.sync.transport

import java.text.Normalizer
import java.util.Locale

/**
 * Relative path validation and Unicode NFC normalization utilities mirrored from Go
 * `internal/sync/transport/path.go`.
 */
object TransportPath {

    /**
     * Validates and normalizes a non-empty relative file or directory path.
     * Rules:
     * - forward slashes only; backslashes, colons, NUL and control characters are rejected;
     * - no leading or trailing `/`, no empty segments (`a//b`), no `.` or `..` segments;
     * - Unicode NFC normalized.
     */
    fun cleanRelPath(raw: String): String {
        if (raw.isEmpty()) {
            throw TransportException.InvalidPath("transport: empty path")
        }
        return cleanRelCommon(raw)
    }

    /**
     * Validates and normalizes a relative directory path.
     * An empty string represents the transport root.
     */
    fun cleanRelDir(raw: String): String {
        if (raw.isEmpty()) return ""
        return cleanRelCommon(raw)
    }

    /**
     * Returns a case-insensitive, NFC-normalized comparison key for a cleaned relative path.
     */
    fun pathKey(cleanPath: String): String =
        Normalizer.normalize(cleanPath, Normalizer.Form.NFC).lowercase(Locale.ROOT)

    /**
     * Splits a cleaned relative path into its parent directory (`""` for root) and base name.
     */
    fun splitDirBase(cleanPath: String): Pair<String, String> {
        val idx = cleanPath.lastIndexOf('/')
        if (idx < 0) return "" to cleanPath
        return cleanPath.substring(0, idx) to cleanPath.substring(idx + 1)
    }

    /**
     * Joins a relative directory (`""` for root) and child relative path/name with `/`.
     */
    fun joinPath(dir: String, child: String): String {
        val cleanDir = cleanRelDir(dir)
        val cleanChild = cleanRelDir(child)
        return when {
            cleanDir.isEmpty() -> cleanChild
            cleanChild.isEmpty() -> cleanDir
            else -> "$cleanDir/$cleanChild"
        }
    }

    private fun cleanRelCommon(raw: String): String {
        for (ch in raw) {
            val code = ch.code
            if (code < 0x20 || code == 0x7f) {
                throw TransportException.InvalidPath("transport: control character in '$raw'")
            }
            if (ch == '\\') {
                throw TransportException.InvalidPath("transport: backslash not allowed in '$raw'")
            }
            if (ch == ':') {
                throw TransportException.InvalidPath("transport: colon not allowed in '$raw'")
            }
        }

        if (raw.startsWith('/') || raw.endsWith('/')) {
            throw TransportException.InvalidPath("transport: leading or trailing slash in '$raw'")
        }

        val normalized = Normalizer.normalize(raw, Normalizer.Form.NFC)
        val segments = normalized.split('/')
        for (seg in segments) {
            if (seg.isEmpty()) {
                throw TransportException.InvalidPath("transport: empty segment in '$raw'")
            }
            if (seg == "." || seg == "..") {
                throw TransportException.InvalidPath("transport: dot segment '$seg' in '$raw'")
            }
        }
        return segments.joinToString("/")
    }
}
