package com.elyon.spike

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.PowerManager
import android.os.SystemClock
import android.util.Log
import java.io.BufferedOutputStream
import java.io.DataInputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit

/**
 * Service de premier plan du Sprint 0 : une seule connexion TCP persistante
 * vers le PC, keepalive, reception des copies du PC (notification « Copie
 * depuis PC — Appuyer pour copier »), envoi des copies du telephone et mesure
 * de latence. Toutes les observations vont dans logcat (etiquette ElyonSpike)
 * et dans le journal affiche par MainActivity.
 */
class SpikeService : Service() {

    companion object {
        const val TAG = "ElyonSpike"
        const val EXTRA_HOST = "host"
        const val EXTRA_PORT = "port"
        const val EXTRA_KEEPALIVE_S = "keepalive"
        private const val CHANNEL_SERVICE = "service"
        private const val CHANNEL_CLIP = "clip"
        private const val ID_SERVICE = 1
        private const val ID_CLIP = 2

        @Volatile
        var instance: SpikeService? = null
            private set

        /** Journal en memoire pour l'ecran de controle (100 lignes). */
        val journal = ArrayDeque<String>()
        var onJournal: (() -> Unit)? = null

        fun log(msg: String) {
            Log.i(TAG, msg)
            val line = "%tT %s".format(System.currentTimeMillis(), msg)
            synchronized(journal) {
                journal.addFirst(line)
                while (journal.size > 100) journal.removeLast()
            }
            onJournal?.invoke()
        }

        /** Texte recu du PC, en attente d'un appui sur la notification. */
        @Volatile
        var pendingClip: String? = null
    }

    private lateinit var worker: HandlerThread
    private lateinit var handler: Handler
    @Volatile private var socket: Socket? = null
    @Volatile private var out: BufferedOutputStream? = null
    private val sendLock = Any()
    private val pongs = ArrayBlockingQueue<ByteArray>(4)
    private var host = "10.0.2.2"
    private var port = 41235
    private var keepaliveS = 30L
    private var lastKeepalive = 0L
    @Volatile private var stopping = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        worker = HandlerThread("elyon-net").apply { start() }
        handler = Handler(worker.looper)
        createChannels()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        intent?.getStringExtra(EXTRA_HOST)?.let { host = it }
        intent?.getIntExtra(EXTRA_PORT, port)?.let { port = it }
        intent?.getLongExtra(EXTRA_KEEPALIVE_S, keepaliveS)?.let { keepaliveS = it }
        val notif = Notification.Builder(this, CHANNEL_SERVICE)
            .setSmallIcon(R.drawable.ic_tile)
            .setContentTitle("Elyon Sprint 0")
            .setContentText("Connexion au PC $host:$port")
            .setOngoing(true)
            .build()
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(ID_SERVICE, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(ID_SERVICE, notif)
        }
        stopping = false
        handler.removeCallbacksAndMessages(null)
        handler.post { connect() }
        return START_STICKY
    }

    override fun onDestroy() {
        stopping = true
        handler.removeCallbacksAndMessages(null)
        closeSocket()
        worker.quitSafely()
        instance = null
        log("service arrete")
        super.onDestroy()
    }

    private fun createChannels() {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL_SERVICE, "Service Elyon", NotificationManager.IMPORTANCE_MIN)
        )
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL_CLIP, "Copies du PC", NotificationManager.IMPORTANCE_HIGH).apply {
                // Cahier des charges : notification discrete, sans apercu sur ecran verrouille.
                lockscreenVisibility = Notification.VISIBILITY_PRIVATE
            }
        )
    }

    // ---- Connexion -------------------------------------------------------

    private fun connect() {
        if (stopping) return
        val t0 = SystemClock.elapsedRealtime()
        try {
            val s = Socket()
            s.tcpNoDelay = true
            s.keepAlive = true
            s.connect(InetSocketAddress(host, port), 5000)
            socket = s
            out = BufferedOutputStream(s.getOutputStream())
            log("connecte a $host:$port en ${SystemClock.elapsedRealtime() - t0} ms")
            send(Wire.HELLO, "${Build.MANUFACTURER} ${Build.MODEL} Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})".toByteArray())
            Thread({ readLoop(s) }, "elyon-read").start()
            lastKeepalive = SystemClock.elapsedRealtime()
            scheduleKeepalive()
        } catch (e: Exception) {
            log("connexion impossible : ${e.message} ; nouvel essai dans 5 s")
            handler.postDelayed({ connect() }, 5000)
        }
    }

    private fun closeSocket() {
        try { socket?.close() } catch (_: Exception) {}
        socket = null
        out = null
    }

    private fun readLoop(s: Socket) {
        try {
            val input = DataInputStream(s.getInputStream().buffered())
            while (true) {
                val f = Wire.read(input)
                when (f.type) {
                    Wire.PONG -> pongs.offer(f.data)
                    Wire.CLIP -> onClipFromPc(String(f.data, Charsets.UTF_8))
                    else -> log("trame inconnue 0x%02x".format(f.type))
                }
            }
        } catch (e: Exception) {
            if (!stopping) {
                log("connexion perdue : ${e.message} ; reconnexion dans 2 s")
                closeSocket()
                handler.postDelayed({ connect() }, 2000)
            }
        }
    }

    private fun send(type: Int, data: ByteArray): Boolean {
        val o = out ?: return false
        return try {
            synchronized(sendLock) { Wire.write(o, type, data) }
            true
        } catch (e: Exception) {
            log("envoi impossible : ${e.message}")
            false
        }
    }

    // Keepalive : un minuteur Handler, sans wakelock. En mode Doze, le
    // processeur dort et le minuteur glisse : c'est ce que le Sprint 0 mesure
    // (ecarts entre deux KEEPALIVE dans le journal du PC).
    private val keepalive = object : Runnable {
        override fun run() {
            val now = SystemClock.elapsedRealtime()
            val drift = (now - lastKeepalive) / 1000.0
            lastKeepalive = now
            val pm = getSystemService(PowerManager::class.java)
            val idle = pm.isDeviceIdleMode
            if (send(Wire.PING, "K idle=$idle ecart=${"%.1f".format(drift)}s".toByteArray())) {
                log("keepalive (Doze=$idle, ecart reel ${"%.1f".format(drift)} s)")
            }
            if (socket != null) handler.postDelayed(this, keepaliveS * 1000)
        }
    }

    /** Un seul minuteur de keepalive, meme apres une reconnexion. */
    private fun scheduleKeepalive() {
        handler.removeCallbacks(keepalive)
        handler.postDelayed(keepalive, keepaliveS * 1000)
    }

    /**
     * Controle du Sprint 0 : lecture directe du presse-papiers depuis le
     * service, sans passer par la tuile, apres delayMs (le temps de quitter
     * l'application). Android 10+ doit la refuser.
     */
    fun tryReadLater(delayMs: Long) {
        log("lecture directe programmee dans ${delayMs / 1000} s")
        android.os.Handler(mainLooper).postDelayed({
            val cm = getSystemService(android.content.ClipboardManager::class.java)
            val clip = cm.primaryClip
            log("lecture directe en arriere-plan : " +
                if (clip == null) "REFUSEE par Android (primaryClip = null)" else "AUTORISEE (${clip.itemCount} element)")
        }, delayMs)
    }

    // ---- Flux 4 : PC -> Android -----------------------------------------

    private fun onClipFromPc(text: String) {
        pendingClip = text
        val pm = getSystemService(PowerManager::class.java)
        log("CLIP du PC (${text.length} car., Doze=${pm.isDeviceIdleMode}) : ${text.take(60)}")
        val tap = PendingIntent.getBroadcast(
            this, 0, Intent(this, CopyReceiver::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val notif = Notification.Builder(this, CHANNEL_CLIP)
            .setSmallIcon(R.drawable.ic_tile)
            .setContentTitle("Copié depuis PC — Appuyer pour copier")
            .setContentText(text.take(120))
            .setContentIntent(tap)
            .setAutoCancel(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setPublicVersion(
                Notification.Builder(this, CHANNEL_CLIP)
                    .setSmallIcon(R.drawable.ic_tile)
                    .setContentTitle("Copié depuis PC — Appuyer pour copier")
                    .build()
            )
            .build()
        getSystemService(NotificationManager::class.java).notify(ID_CLIP, notif)
    }

    // ---- Flux 2/3 : Android -> PC ---------------------------------------

    /** Envoie une copie du telephone au PC (tuile, partage, ecran). */
    fun sendClip(text: String, source: String, startedAt: Long) {
        handler.post {
            val ok = send(Wire.CLIP, text.toByteArray(Charsets.UTF_8))
            val ms = SystemClock.elapsedRealtime() - startedAt
            log("CLIP vers PC via $source : ${text.length} car., ${if (ok) "envoye" else "ECHEC"} en $ms ms depuis le geste")
        }
    }

    // ---- Mesure de latence ----------------------------------------------

    /** n allers-retours sequentiels de payload octets ; resultat au PC et au journal. */
    fun measureLatency(n: Int, payload: Int) {
        Thread({
            if (socket == null) { log("mesure impossible : pas connecte"); return@Thread }
            pongs.clear()
            val rtts = ArrayList<Double>(n)
            val body = ByteArray(payload) { 'x'.code.toByte() }.also { it[0] = 'L'.code.toByte() }
            var lost = 0
            repeat(n) {
                val t0 = System.nanoTime()
                if (!send(Wire.PING, body)) return@Thread
                val pong = pongs.poll(2, TimeUnit.SECONDS)
                if (pong == null) lost++ else rtts.add((System.nanoTime() - t0) / 1e6)
            }
            rtts.sort()
            fun pct(p: Double) = if (rtts.isEmpty()) Double.NaN else rtts[((rtts.size - 1) * p).toInt()]
            val report = buildString {
                append("Latence aller-retour, $n envois de $payload octets ($host:$port)\n")
                append("  min %.2f ms | p50 %.2f ms | p95 %.2f ms | p99 %.2f ms | max %.2f ms\n".format(
                    rtts.firstOrNull() ?: Double.NaN, pct(0.50), pct(0.95), pct(0.99), rtts.lastOrNull() ?: Double.NaN))
                append("  perdus : $lost\n")
                append("  ${Build.MODEL} API ${Build.VERSION.SDK_INT}")
            }
            send(Wire.REPORT, report.toByteArray())
            log(report.replace('\n', ' '))
        }, "elyon-latency").start()
    }
}
