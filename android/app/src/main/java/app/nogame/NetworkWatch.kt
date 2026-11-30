package app.nogame

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Handler
import android.os.Looper

/**
 * Watches the Wi-Fi: when the phone joins one (back in range, or after
 * the Wi-Fi was off), No-Game looks for the desktop there, syncs, and
 * links its timer again, without waiting for the app to be opened; when
 * it leaves, the link is closed. A moment's wait first: a network that
 * has just come up doesn't route yet.
 */
object NetworkWatch {
    private const val SETTLE_MS = 2_000L
    private val main = Handler(Looper.getMainLooper())

    fun start(app: NoGameApp) {
        val cm = app.getSystemService(ConnectivityManager::class.java)
        val wifi = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET)
            .build()
        try {
            cm.registerNetworkCallback(wifi, object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    main.removeCallbacksAndMessages(null)
                    main.postDelayed({ joined(app) }, SETTLE_MS)
                }

                override fun onLost(network: Network) {
                    main.postDelayed({ TimerService.update(app) }, SETTLE_MS)
                }
            })
        } catch (e: Exception) {
            // Without it, the app catches up when it's next opened.
        }
    }

    private fun joined(app: NoGameApp) {
        if (!app.repo.desktop.value.paired) return
        Discovery.look(app)
        TimerService.update(app)
        // A link still open belongs to the old network: start it afresh,
        // now, and sync (the core's reconnect does both).
        Thread {
            try {
                app.core.reconnect()
            } catch (e: Exception) {
            }
        }.start()
    }
}
