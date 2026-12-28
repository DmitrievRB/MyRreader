package com.myreader.app.sync.direct

import java.net.InetSocketAddress
import java.net.Socket
import java.net.URL
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Locale
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManager
import javax.net.ssl.X509TrustManager

data class ServerTlsProbeResult(
    val certFp: String,
    val sas: String,
)

/**
 * TLS certificate pinning + TOFU verification helper for [DirectLanTransport].
 * Verifies the leaf X.509 certificate SHA-256 fingerprint instead of hostname SANs,
 * allowing seamless DHCP IP rediscovery without weakening transport security.
 */
object PinnedTlsClient {
    const val DEFAULT_CONNECT_TIMEOUT_MS = 10_000
    const val DEFAULT_READ_TIMEOUT_MS = 30_000

    fun computeCertFingerprint(cert: X509Certificate): String =
        computeCertFingerprint(cert.encoded)

    fun computeCertFingerprint(derBytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(derBytes)
        return digest.joinToString("") { "%02x".format(it) }
    }

    fun formatSas(certFp: String): String {
        val clean = certFp.replace(":", "").trim().uppercase(Locale.ROOT)
        if (clean.length < 16) return clean
        return "${clean.substring(0, 4)}-${clean.substring(4, 8)}-${clean.substring(8, 12)}-${clean.substring(12, 16)}"
    }

    fun normalizeFingerprint(certFp: String): String =
        certFp.replace(":", "").trim().lowercase(Locale.ROOT)

    fun createPinnedSslSocketFactory(expectedCertFp: String): Pair<SSLSocketFactory, HostnameVerifier> {
        val expected = normalizeFingerprint(expectedCertFp)
        require(expected.length == 64) { "Некорректный отпечаток сертификата" }

        val trustManager = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit

            override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                val leaf = chain?.firstOrNull()
                    ?: throw CertificateException("Сервер не передал сертификат")
                val actual = computeCertFingerprint(leaf)
                if (actual != expected) {
                    throw CertificateException("Отпечаток сертификата не совпадает: $actual")
                }
            }

            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }

        val sslCtx = SSLContext.getInstance("TLS")
        sslCtx.init(null, arrayOf<TrustManager>(trustManager), SecureRandom())
        val verifier = HostnameVerifier { _, session ->
            val peerLeaf = runCatching { session.peerCertificates.firstOrNull() as? X509Certificate }.getOrNull()
                ?: return@HostnameVerifier false
            computeCertFingerprint(peerLeaf) == expected
        }
        return sslCtx.socketFactory to verifier
    }

    /**
     * Performs a TOFU TLS handshake with [host]:[port] to extract the server's leaf certificate
     * fingerprint and human-readable 4-group SAS verification code for manual pairing.
     */
    fun probeServerTls(
        host: String,
        port: Int,
        timeoutMs: Int = DEFAULT_CONNECT_TIMEOUT_MS,
    ): ServerTlsProbeResult {
        var capturedLeaf: X509Certificate? = null
        val tofuTrust = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
            override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                capturedLeaf = chain?.firstOrNull()
                    ?: throw CertificateException("Сервер не передал сертификат")
            }
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }
        val sslCtx = SSLContext.getInstance("TLS")
        sslCtx.init(null, arrayOf<TrustManager>(tofuTrust), SecureRandom())

        Socket().use { rawSocket ->
            rawSocket.connect(InetSocketAddress(host.trim(), port), timeoutMs)
            rawSocket.soTimeout = timeoutMs
            val sslSocket = sslCtx.socketFactory.createSocket(rawSocket, host.trim(), port, true) as SSLSocket
            sslSocket.use { sock ->
                sock.startHandshake()
                val leaf = capturedLeaf
                    ?: (sock.session.peerCertificates.firstOrNull() as? X509Certificate)
                    ?: throw CertificateException("Не удалось прочитать сертификат сервера")
                val fp = computeCertFingerprint(leaf)
                return ServerTlsProbeResult(certFp = fp, sas = formatSas(fp))
            }
        }
    }

    fun openPinnedConnection(
        urlString: String,
        expectedCertFp: String,
        connectTimeoutMs: Int = DEFAULT_CONNECT_TIMEOUT_MS,
        readTimeoutMs: Int = DEFAULT_READ_TIMEOUT_MS,
    ): HttpsURLConnection {
        val (factory, verifier) = createPinnedSslSocketFactory(expectedCertFp)
        val conn = (URL(urlString).openConnection() as HttpsURLConnection)
        conn.sslSocketFactory = factory
        conn.hostnameVerifier = verifier
        conn.connectTimeout = connectTimeoutMs
        conn.readTimeout = readTimeoutMs
        return conn
    }
}
