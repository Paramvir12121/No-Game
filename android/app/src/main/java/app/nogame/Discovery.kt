package app.nogame

import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper

/**
 * Finds the paired desktop on the Wi-Fi (mDNS, Android's NsdManager): it
 * announces itself as "_nogame._tcp", named by its device id. Its current
 * address goes to the core, tried first from then on, so a new address
 * from the router doesn't mean pairing again. Looks for a few seconds.
 */
object Discovery {
    private const val TYPE = "_nogame._tcp"
    private const val LOOK_MS = 10_000L

    /** Long enough for the desktop to be found, most times, after look. */
    const val FIND_MS = 4_000L

    @Volatile private var looking = false

    fun look(app: NoGameApp) {
        if (looking || !app.repo.desktop.value.paired) return
        looking = true
        val nsd = app.getSystemService(NsdManager::class.java)
        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(serviceType: String) {}
            override fun onDiscoveryStopped(serviceType: String) { looking = false }
            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) { looking = false }
            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) { looking = false }
            override fun onServiceLost(info: NsdServiceInfo) {}
            override fun onServiceFound(info: NsdServiceInfo) { resolve(app, nsd, info) }
        }
        try {
            nsd.discoverServices(TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
        } catch (e: Exception) {
            looking = false
            return
        }
        Handler(Looper.getMainLooper()).postDelayed({
            try {
                nsd.stopServiceDiscovery(listener)
            } catch (e: Exception) {
            }
            looking = false
        }, LOOK_MS)
    }

    @Suppress("DEPRECATION") // resolveService, host: the way that works from Android 10 on
    private fun resolve(app: NoGameApp, nsd: NsdManager, info: NsdServiceInfo) {
        nsd.resolveService(info, object : NsdManager.ResolveListener {
            override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) {}
            override fun onServiceResolved(info: NsdServiceInfo) {
                val host = info.host?.hostAddress ?: return
                Thread {
                    try {
                        // The service's name is the desktop's device id.
                        app.core.foundDesktop(info.serviceName, host.substringBefore('%'), info.port.toLong())
                    } catch (e: Exception) {
                    }
                }.start()
            }
        })
    }
}
