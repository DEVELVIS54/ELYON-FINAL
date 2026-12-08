package com.elyon.core.net

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.util.Log
import java.net.InetSocketAddress
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/**
 * Recherche du PC par mDNS (_elyon._tcp.local) avec le service systeme
 * NsdManager : aucune bibliotheque. Le PC est reconnu par son enregistrement
 * TXT « id » (Handshake.mdnsId de son UUID) ; ni l'UUID ni le nom du PC ne
 * sont diffuses. Le MulticastLock n'est tenu que le temps de la recherche, et
 * la recherche n'est lancee que par la boucle de reconnexion (jamais en
 * balayage periodique).
 */
class Discovery(context: Context) : PcFinder {
    private val app = context.applicationContext
    private val nsd = app.getSystemService(NsdManager::class.java)
    private val wifi = app.getSystemService(WifiManager::class.java)

    override fun find(pcUuid: String, timeoutMs: Long): List<InetSocketAddress> {
        val wanted = Handshake.mdnsId(pcUuid)
        val found = LinkedBlockingQueue<NsdServiceInfo>()
        val lock = wifi?.createMulticastLock("elyon-mdns")?.apply { setReferenceCounted(false); acquire() }
        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(serviceType: String) {}
            override fun onDiscoveryStopped(serviceType: String) {}
            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                Log.i(TAG, "mDNS : recherche impossible ($errorCode)")
            }
            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {}
            override fun onServiceFound(info: NsdServiceInfo) {
                found.offer(info)
            }
            override fun onServiceLost(info: NsdServiceInfo) {}
        }
        val out = ArrayList<InetSocketAddress>()
        try {
            nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
            val deadline = System.currentTimeMillis() + timeoutMs
            while (out.isEmpty()) {
                val left = deadline - System.currentTimeMillis()
                if (left <= 0) break
                val info = found.poll(left, TimeUnit.MILLISECONDS) ?: break
                resolve(info, left)?.let { r ->
                    val id = r.attributes["id"]?.let { String(it, Charsets.US_ASCII) }
                    @Suppress("DEPRECATION")
                    val host = r.host
                    if (id == wanted && host != null) out.add(InetSocketAddress(host, r.port))
                }
            }
        } catch (e: Exception) {
            Log.i(TAG, "mDNS : ${e.message}")
        } finally {
            try { nsd.stopServiceDiscovery(listener) } catch (_: Exception) {}
            lock?.release()
        }
        return out
    }

    /** Resolution d'un service (une a la fois, comme l'exige NsdManager). */
    @Suppress("DEPRECATION")
    private fun resolve(info: NsdServiceInfo, timeoutMs: Long): NsdServiceInfo? {
        val result = LinkedBlockingQueue<Any>()
        nsd.resolveService(info, object : NsdManager.ResolveListener {
            override fun onResolveFailed(serviceInfo: NsdServiceInfo, errorCode: Int) {
                result.offer(errorCode)
            }
            override fun onServiceResolved(serviceInfo: NsdServiceInfo) {
                result.offer(serviceInfo)
            }
        })
        return result.poll(timeoutMs.coerceAtMost(3_000), TimeUnit.MILLISECONDS) as? NsdServiceInfo
    }

    companion object {
        private const val TAG = "ElyonMdns"
        const val SERVICE_TYPE = "_elyon._tcp"
    }
}
