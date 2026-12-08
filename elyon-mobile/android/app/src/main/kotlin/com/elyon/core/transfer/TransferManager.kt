package com.elyon.core.transfer

import com.elyon.core.crypto.Crypto
import com.elyon.core.protocol.FrameType
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

/**
 * Transferts de fichiers dans les deux sens (docs/modules/transfer.md),
 * independant d'Android : le stockage passe par [FileSink], l'envoi des
 * trames par [send]. Deroulement : FILE_OFFER, puis FILE_ACCEPT ou FILE_CANCEL ;
 * blocs dans l'ordre ; FILE_END avec SHA-256 ; tout ecart efface le fichier.
 */
class TransferManager(
    private val sink: FileSink,
    private val events: Events,
    private val send: (type: Int, payload: ByteArray) -> Unit,
    /** En dessous (octets), un fichier recu est accepte sans demander ; 0 = toujours demander. */
    @Volatile var autoAcceptMaxBytes: Long = 10L shl 20,
    private val answerTimeoutMs: Long = 120_000,
    private val idleTimeoutMs: Long = 60_000,
) {
    interface FileSink {
        fun create(name: String, size: Long): Target
    }

    interface Target {
        val out: OutputStream
        /** Rend le fichier visible ; renvoie son emplacement lisible. */
        fun commit(): String
        fun abort()
    }

    interface Events {
        /** Demande a l'utilisateur ; reply(true) accepte. */
        fun askAccept(id: String, name: String, size: Long, reply: (Boolean) -> Unit)
        fun onProgress(id: String, name: String, done: Long, total: Long, incoming: Boolean)
        fun onReceived(id: String, name: String, location: String, size: Long)
        fun onSent(id: String, name: String, size: Long)
        fun onFailed(id: String, name: String, reason: Int, incoming: Boolean)
    }

    private class Incoming(val offer: TransferFrames.Offer) {
        var target: TransferManager.Target? = null
        var written = 0L
        val digest: MessageDigest = MessageDigest.getInstance("SHA-256")
        var idle: ScheduledFuture<*>? = null
        var lastProgress = 0L
    }

    private class Outgoing(val name: String) {
        val answered = CountDownLatch(1)
        @Volatile var accepted = false
        @Volatile var cancelled = false
    }

    private val incoming = ConcurrentHashMap<String, Incoming>()
    private val outgoing = ConcurrentHashMap<String, Outgoing>()
    private val timers = Executors.newSingleThreadScheduledExecutor { Thread(it, "elyon-transfer").apply { isDaemon = true } }

    companion object {
        const val MAX_RECEPTIONS = 4
        private fun key(id: ByteArray) = id.joinToString("") { "%02x".format(it) }
    }

    /** Traite une trame de fichier recue ; false si ce n'en est pas une. */
    fun handle(type: Int, payload: ByteArray): Boolean {
        try {
            when (type) {
                FrameType.FILE_OFFER -> onOffer(TransferFrames.parseOffer(payload))
                FrameType.FILE_BLOCK -> onBlock(TransferFrames.parseBlock(payload))
                FrameType.FILE_END -> onEnd(TransferFrames.parseEnd(payload))
                FrameType.FILE_ACCEPT -> outgoing[key(TransferFrames.parseId(payload))]?.let { it.accepted = true; it.answered.countDown() }
                FrameType.FILE_CANCEL -> onCancel(TransferFrames.parseCancel(payload))
                else -> return false
            }
        } catch (e: TransferFrames.BadFrameException) {
            // trame mal formee : ignoree (le transfert expirera)
        }
        return true
    }

    // ---- Reception -------------------------------------------------------

    private fun onOffer(o: TransferFrames.Offer) {
        val k = key(o.id)
        if (incoming.containsKey(k)) return
        if (incoming.size >= MAX_RECEPTIONS) return cancel(o.id, TransferFrames.Reason.BUSY)
        if (o.size > TransferFrames.MAX_FILE_SIZE) return cancel(o.id, TransferFrames.Reason.TOO_LARGE)
        val name = TransferFrames.safeName(o.name)
        val inc = Incoming(TransferFrames.Offer(o.id, o.size, name))
        incoming[k] = inc
        val auto = autoAcceptMaxBytes
        if (auto > 0 && o.size <= auto) {
            accept(k)
        } else {
            armIdle(k, inc, answerTimeoutMs)
            events.askAccept(k, name, o.size) { yes -> if (yes) accept(k) else refuse(k) }
        }
    }

    private fun accept(k: String) {
        val inc = incoming[k] ?: return
        try {
            inc.target = sink.create(inc.offer.name, inc.offer.size)
        } catch (e: Exception) {
            incoming.remove(k)
            cancel(inc.offer.id, TransferFrames.Reason.IO)
            events.onFailed(k, inc.offer.name, TransferFrames.Reason.IO, true)
            return
        }
        armIdle(k, inc, idleTimeoutMs)
        send(FrameType.FILE_ACCEPT, TransferFrames.encodeId(inc.offer.id))
        if (inc.offer.size == 0L) events.onProgress(k, inc.offer.name, 0, 0, true)
    }

    private fun refuse(k: String) {
        val inc = incoming.remove(k) ?: return
        inc.idle?.cancel(false)
        cancel(inc.offer.id, TransferFrames.Reason.REFUSED)
        events.onFailed(k, inc.offer.name, TransferFrames.Reason.REFUSED, true)
    }

    private fun onBlock(b: TransferFrames.Block) {
        val k = key(b.id)
        val inc = incoming[k] ?: return
        val t = inc.target ?: return fail(k, TransferFrames.Reason.CORRUPT, notifyPeer = true)
        if (b.offset != inc.written || inc.written + b.data.size > inc.offer.size) {
            return fail(k, TransferFrames.Reason.CORRUPT, notifyPeer = true)
        }
        try {
            t.out.write(b.data)
        } catch (e: IOException) {
            return fail(k, TransferFrames.Reason.IO, notifyPeer = true)
        }
        inc.digest.update(b.data)
        inc.written += b.data.size
        armIdle(k, inc, idleTimeoutMs)
        val now = System.currentTimeMillis()
        if (now - inc.lastProgress > 300 || inc.written == inc.offer.size) {
            inc.lastProgress = now
            events.onProgress(k, inc.offer.name, inc.written, inc.offer.size, true)
        }
    }

    private fun onEnd(e: TransferFrames.End) {
        val k = key(e.id)
        val inc = incoming[k] ?: return
        val t = inc.target ?: return fail(k, TransferFrames.Reason.CORRUPT, notifyPeer = true)
        if (inc.written != inc.offer.size || !inc.digest.digest().contentEquals(e.sha256)) {
            return fail(k, TransferFrames.Reason.CORRUPT, notifyPeer = true)
        }
        incoming.remove(k)
        inc.idle?.cancel(false)
        try {
            t.out.close()
            val where = t.commit()
            events.onReceived(k, inc.offer.name, where, inc.offer.size)
        } catch (ex: Exception) {
            t.abort()
            cancel(inc.offer.id, TransferFrames.Reason.IO)
            events.onFailed(k, inc.offer.name, TransferFrames.Reason.IO, true)
        }
    }

    private fun onCancel(c: TransferFrames.Cancel) {
        val k = key(c.id)
        outgoing[k]?.let { it.cancelled = true; it.answered.countDown() }
        if (incoming.containsKey(k)) fail(k, c.reason, notifyPeer = false)
    }

    private fun fail(k: String, reason: Int, notifyPeer: Boolean) {
        val inc = incoming.remove(k) ?: return
        inc.idle?.cancel(false)
        try { inc.target?.out?.close() } catch (_: Exception) {}
        inc.target?.abort()
        if (notifyPeer) cancel(inc.offer.id, reason)
        events.onFailed(k, inc.offer.name, reason, true)
    }

    private fun armIdle(k: String, inc: Incoming, ms: Long) {
        inc.idle?.cancel(false)
        inc.idle = timers.schedule({ fail(k, TransferFrames.Reason.TIMEOUT, notifyPeer = true) }, ms, TimeUnit.MILLISECONDS)
    }

    private fun cancel(id: ByteArray, reason: Int) {
        try { send(FrameType.FILE_CANCEL, TransferFrames.encodeCancel(id, reason)) } catch (_: Exception) {}
    }

    // ---- Envoi -----------------------------------------------------------

    /**
     * Envoie un fichier (bloquant : a appeler hors du fil principal). Renvoie
     * true si le destinataire a tout recu.
     */
    fun sendFile(name: String, size: Long, open: () -> InputStream): Boolean {
        val id = Crypto.randomBytes(TransferFrames.ID_SIZE)
        val k = key(id)
        val safe = TransferFrames.safeName(name)
        val out = Outgoing(safe)
        outgoing[k] = out
        try {
            send(FrameType.FILE_OFFER, TransferFrames.encodeOffer(TransferFrames.Offer(id, size, safe)))
            if (!out.answered.await(answerTimeoutMs, TimeUnit.MILLISECONDS)) {
                cancel(id, TransferFrames.Reason.TIMEOUT)
                events.onFailed(k, safe, TransferFrames.Reason.TIMEOUT, false)
                return false
            }
            if (!out.accepted || out.cancelled) {
                events.onFailed(k, safe, TransferFrames.Reason.REFUSED, false)
                return false
            }
            val md = MessageDigest.getInstance("SHA-256")
            val buf = ByteArray(TransferFrames.BLOCK_SIZE)
            var offset = 0L
            var last = 0L
            open().use { input ->
                while (offset < size) {
                    if (out.cancelled) {
                        events.onFailed(k, safe, TransferFrames.Reason.CANCELLED, false)
                        return false
                    }
                    val n = input.read(buf, 0, minOf(buf.size.toLong(), size - offset).toInt())
                    if (n <= 0) {
                        cancel(id, TransferFrames.Reason.IO)
                        events.onFailed(k, safe, TransferFrames.Reason.IO, false)
                        return false
                    }
                    md.update(buf, 0, n)
                    send(FrameType.FILE_BLOCK, TransferFrames.encodeBlock(id, offset, buf, n))
                    offset += n
                    val now = System.currentTimeMillis()
                    if (now - last > 300 || offset == size) {
                        last = now
                        events.onProgress(k, safe, offset, size, false)
                    }
                }
            }
            send(FrameType.FILE_END, TransferFrames.encodeEnd(id, md.digest()))
            events.onSent(k, safe, size)
            return true
        } catch (e: Exception) {
            cancel(id, TransferFrames.Reason.IO)
            events.onFailed(k, safe, TransferFrames.Reason.IO, false)
            return false
        } finally {
            outgoing.remove(k)
        }
    }

    /** Le PC s'est deconnecte : tout transfert en cours est abandonne. */
    fun peerGone() {
        for (k in incoming.keys.toList()) fail(k, TransferFrames.Reason.CANCELLED, notifyPeer = false)
        for (o in outgoing.values) { o.cancelled = true; o.answered.countDown() }
    }

    fun close() {
        peerGone()
        timers.shutdownNow()
    }
}
