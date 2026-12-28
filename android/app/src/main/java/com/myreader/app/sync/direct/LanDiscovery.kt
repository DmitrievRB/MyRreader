package com.myreader.app.sync.direct

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.coroutines.resume

/**
 * Discovers the desktop sync hub on the local Wi-Fi network via Android's [NsdManager]
 * (`_istochnik-sync._tcp.`) and matches by `deviceId` TXT record to survive DHCP IP changes.
 */
class LanDiscovery(private val context: Context) {

    suspend fun findHostByDeviceId(
        targetDeviceId: String,
        timeoutMs: Long = 5_000L,
    ): Pair<String, Int>? {
        val cleanId = targetDeviceId.trim()
        if (cleanId.isEmpty()) return null
        val nsd = context.getSystemService(Context.NSD_SERVICE) as? NsdManager ?: return null

        return withTimeoutOrNull(timeoutMs) {
            suspendCancellableCoroutine { cont ->
                val finished = AtomicBoolean(false)
                lateinit var discoveryListener: NsdManager.DiscoveryListener

                fun finish(result: Pair<String, Int>?) {
                    if (finished.compareAndSet(false, true)) {
                        runCatching { nsd.stopServiceDiscovery(discoveryListener) }
                        if (cont.isActive) cont.resume(result)
                    }
                }

                discoveryListener = object : NsdManager.DiscoveryListener {
                    override fun onDiscoveryStarted(regType: String) = Unit

                    override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                        if (finished.get()) return
                        @Suppress("DEPRECATION")
                        nsd.resolveService(serviceInfo, object : NsdManager.ResolveListener {
                            override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) = Unit

                            override fun onServiceResolved(resolved: NsdServiceInfo) {
                                if (finished.get()) return
                                val txtBytes = resolved.attributes["deviceId"]
                                val txtId = txtBytes?.let { String(it, StandardCharsets.UTF_8).trim() }.orEmpty()
                                val hostAddr = resolved.host?.hostAddress?.trim().orEmpty()
                                val port = resolved.port
                                if (txtId == cleanId && hostAddr.isNotEmpty() && port > 0) {
                                    finish(hostAddr to port)
                                }
                            }
                        })
                    }

                    override fun onServiceLost(serviceInfo: NsdServiceInfo) = Unit
                    override fun onDiscoveryStopped(serviceType: String) = Unit

                    override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                        finish(null)
                    }

                    override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                        finish(null)
                    }
                }

                cont.invokeOnCancellation {
                    if (finished.compareAndSet(false, true)) {
                        runCatching { nsd.stopServiceDiscovery(discoveryListener) }
                    }
                }

                runCatching {
                    nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, discoveryListener)
                }.onFailure {
                    finish(null)
                }
            }
        }
    }

    companion object {
        const val SERVICE_TYPE = "_istochnik-sync._tcp."
    }
}
