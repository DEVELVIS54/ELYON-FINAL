package com.elyon.core.net

import java.net.InetSocketAddress
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock
import kotlin.random.Random

/** Recherche du PC sur le reseau local (mDNS) ; null ou vide si introuvable. */
fun interface PcFinder {
    fun find(pcUuid: String, timeoutMs: Long): List<InetSocketAddress>
}

/**
 * Boucle de reconnexion (reference : elyon-desktop/internal/net/reconnect.go) :
 * derniere adresse connue, puis adresses trouvees par mDNS (sans retenter la
 * meme), puis attente de 1 s, 2 s, 4 s... jusqu'a 30 s (± 20 %). kick() relance
 * tout de suite (changement de reseau). Une erreur permanente (telephone
 * desappaire) arrete la boucle.
 */
class Reconnector(
    private val dialer: (InetSocketAddress) -> PeerConnection,
    private val finder: PcFinder?,
    private val pcUuid: String,
    initialAddress: InetSocketAddress?,
    private val events: Events,
    private val minDelayMs: Long = 1_000,
    private val maxDelayMs: Long = 30_000,
    private val random: Random = Random.Default,
) {
    interface Events {
        fun onConnecting(address: InetSocketAddress)
        fun onConnected(conn: PeerConnection, address: InetSocketAddress)
        fun onWaiting(delayMs: Long, lastError: Exception?)
        fun onPermanentFailure(e: NetException)
    }

    @Volatile var lastAddress: InetSocketAddress? = initialAddress
        private set
    private val lock = ReentrantLock()
    private val wake = lock.newCondition()
    private var kicked = false
    @Volatile private var stopped = false
    @Volatile private var current: PeerConnection? = null
    private var thread: Thread? = null

    fun start() {
        thread = Thread({ run() }, "elyon-reconnect").apply { isDaemon = true; start() }
    }

    fun stop() {
        stopped = true
        current?.close()
        kick()
        thread?.interrupt()
    }

    /** Relance immediatement (nouveau reseau, retour au premier plan). */
    fun kick() = lock.withLock {
        kicked = true
        wake.signalAll()
    }

    /** Prend en charge une connexion deja etablie (appairage) ; a appeler avant start(). */
    fun adopt(conn: PeerConnection, address: InetSocketAddress?) {
        current = conn
        if (address != null) lastAddress = address
    }

    /** A appeler quand la connexion etablie se ferme : un essai repart tout de suite. */
    fun connectionClosed(conn: PeerConnection) {
        if (current === conn) {
            current = null
            kick()
        }
    }

    /** Delai de la tentative n (0, 1, 2...) : 1 s, 2 s, 4 s ... 30 s, ± 20 %. */
    fun delayFor(attempt: Int): Long {
        val base = (minDelayMs shl minOf(attempt, 20)).coerceAtMost(maxDelayMs)
        val jitter = 0.8 + random.nextDouble() * 0.4
        return (base * jitter).toLong()
    }

    private fun run() {
        var attempt = 0
        while (!stopped) {
            // Une connexion est etablie : attendre qu'elle se ferme (ou un kick).
            if (current?.isOpen == true) {
                waitFor(Long.MAX_VALUE)
                continue
            }
            var lastError: Exception? = null
            val tried = HashSet<InetSocketAddress>()
            val candidates = ArrayList<InetSocketAddress>()
            lastAddress?.let { candidates.add(it) }
            var connected = false
            var i = 0
            var searched = false
            while (!stopped) {
                if (i >= candidates.size) {
                    if (searched || finder == null) break
                    searched = true
                    try {
                        finder.find(pcUuid, 3_000).forEach { if (it !in tried && it !in candidates) candidates.add(it) }
                    } catch (e: Exception) {
                        lastError = e
                    }
                    continue
                }
                val addr = candidates[i++]
                if (!tried.add(addr)) continue
                events.onConnecting(addr)
                try {
                    val c = dialer(addr)
                    current = c
                    lastAddress = addr
                    attempt = 0
                    events.onConnected(c, addr)
                    connected = true
                    break
                } catch (e: NetException) {
                    if (e.permanent) {
                        stopped = true
                        events.onPermanentFailure(e)
                        return
                    }
                    lastError = e
                } catch (e: Exception) {
                    lastError = e
                }
            }
            if (connected || stopped) continue
            val d = delayFor(attempt++)
            events.onWaiting(d, lastError)
            waitFor(d)
        }
    }

    private fun waitFor(ms: Long) {
        lock.withLock {
            if (kicked) {
                kicked = false
                return
            }
            try {
                if (ms == Long.MAX_VALUE) wake.await() else wake.await(ms, java.util.concurrent.TimeUnit.MILLISECONDS)
            } catch (_: InterruptedException) {
            }
            kicked = false
        }
    }
}
