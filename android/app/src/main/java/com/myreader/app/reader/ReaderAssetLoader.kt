package com.myreader.app.reader

import android.content.Context
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.webkit.WebViewAssetLoader
import com.myreader.app.data.storage.AppStorage
import java.io.File
import java.io.FileInputStream

/**
 * Serves bundled reader JS assets (`/assets/`), extracted book illustrations (`/book-media/`),
 * and user fonts (`/fonts/`) over a secure virtual origin `https://appassets.androidplatform.net`.
 */
object ReaderAssetLoader {

    const val READER_INDEX_URL = "https://appassets.androidplatform.net/assets/reader/index.html"

    fun createWebViewClient(
        context: Context,
        storage: AppStorage,
        onPageFinishedCallback: () -> Unit = {},
    ): WebViewClient {
        // ADR-008: Reuse shared JS/Canvas reader engine inside Android WebView via WebViewAssetLoader.
        // ADR-004: Serve extracted media, fonts, and backgrounds directly from disk without base64/IPC.
        val loader = WebViewAssetLoader.Builder()
            .addPathHandler("/assets/", WebViewAssetLoader.AssetsPathHandler(context))
            .addPathHandler("/book-media/", SafeDirectoryPathHandler(storage.mediaCacheDir))
            .addPathHandler("/fonts/", SafeDirectoryPathHandler(storage.fontsDir))
            .addPathHandler("/backgrounds/", SafeDirectoryPathHandler(storage.backgroundsDir))
            .build()

        return object : WebViewClient() {
            override fun shouldInterceptRequest(
                view: WebView?,
                request: WebResourceRequest?,
            ): WebResourceResponse? {
                val url = request?.url ?: return null
                return loader.shouldInterceptRequest(url)
            }

            override fun onPageFinished(view: WebView?, url: String?) {
                super.onPageFinished(view, url)
                onPageFinishedCallback()
            }
        }
    }

    private class SafeDirectoryPathHandler(private val rootDir: File) : WebViewAssetLoader.PathHandler {
        override fun handle(path: String): WebResourceResponse? {
            return runCatching {
                val clean = path.trimStart('/')
                if (clean.isEmpty()) return null
                val rootCanon = rootDir.canonicalFile
                val target = File(rootCanon, clean).canonicalFile
                // ADR-004: Confine virtual origin requests strictly inside rootDir.
                if (!target.path.startsWith(rootCanon.path + File.separator) || !target.isFile) {
                    return null
                }
                val mime = guessMimeType(target.name)
                WebResourceResponse(mime, null, FileInputStream(target))
            }.getOrNull()
        }

        private fun guessMimeType(fileName: String): String {
            return when (fileName.substringAfterLast('.', "").lowercase()) {
                "png" -> "image/png"
                "jpg", "jpeg" -> "image/jpeg"
                "gif" -> "image/gif"
                "webp" -> "image/webp"
                "svg" -> "image/svg+xml"
                "ttf" -> "font/ttf"
                "otf" -> "font/otf"
                "woff2" -> "font/woff2"
                "js" -> "application/javascript"
                "html" -> "text/html"
                "css" -> "text/css"
                else -> "application/octet-stream"
            }
        }
    }
}
