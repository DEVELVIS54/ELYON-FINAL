package com.elyon.core.net

import com.elyon.core.crypto.Crypto
import com.elyon.core.crypto.SessionKeys
import com.elyon.core.protocol.FrameType
import com.elyon.core.protocol.Message
import com.elyon.core.protocol.Receiver
import com.elyon.core.protocol.Sender
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.DataInputStream
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/** Parametres d'une connexion vers le PC (cote telephone). */
class DialConfig(
    val phoneUuid: String,
    val pcUuid: String,
    val key: ByteArray,
    /** Present seulement pour le premier appairage (QR code). */
    val token: ByteArray? = null,
    val handshakeTimeoutMs: Int = 10_000,
    val idleTimeoutMs: Int = 45_000,
)

/**
 * Connexion TCP persistante et chiffree vers le PC (reference :
 * elyon-desktop/internal/net/client.go et conn.go). Une trame part sous
 * verrou ; un PING part si rien n'a ete envoye depuis pingIntervalMs ; la
 * connexion est coupee si rien n'est recu pendant idleTimeoutMs.
 */
class PeerConnection private constructor(
    private val socket: Socket,
    private val input: DataInputStream,
    private val out: BufferedOutputStream,
    private val sender: Sender,
    private val receiver: Receiver,
    val pcUuid: String,
) {
    interface Listener {
        fun onMessage(conn: PeerConnection, m: Message)
        fun onClosed(conn: PeerConnection, cause: Exception?)
    }

    private val closed = AtomicBoolean(false)
    private val timer = Executors.newSingleThreadScheduledExecutor { Thread(it, "elyon-ping").apply { isDaemon = true } }
    private var pingTask: ScheduledFuture<*>? = null
    @Volatile var pingIntervalMs: Long = 15_000
        set(v) {
            field = v
            resetPing()
        }
    val remote: String get() = "${socket.inetAddress.hostAddress}:${socket.port}"

    companion object {
        /** Connexion et poignee de main (10 s au plus). */
        fun dial(host: String, port: Int, cfg: DialConfig, listener: Listener): PeerConnection {
            val self = Handshake.normalizeUuid(cfg.phoneUuid)
            val peer = Handshake.normalizeUuid(cfg.pcUuid)
            require(cfg.key.size == Crypto.KEY_SIZE) { "K_master de 32 octets attendue" }
            val s = Socket()
            try {
                s.tcpNoDelay = true
                s.keepAlive = true
                s.connect(InetSocketAddress(host, port), cfg.handshakeTimeoutMs)
                s.soTimeout = cfg.handshakeTimeoutMs
                val input = DataInputStream(BufferedInputStream(s.getInputStream(), 64 * 1024))
                val out = BufferedOutputStream(s.getOutputStream(), 64 * 1024)
                val pair = cfg.token != null
                val halfSalt = Crypto.randomBytes(Handshake.HALF_SALT)
                Handshake.writeHello(out, Handshake.Hello(if (pair) Handshake.MODE_PAIR else Handshake.MODE_RESUME, self, halfSalt))
                val sh = Handshake.readHello(input)
                if (sh.uuid != peer) throw PeerMismatchException()
                when (sh.code) {
                    Handshake.STATUS_OK -> {}
                    Handshake.STATUS_NO_PAIRING -> throw PairingClosedException()
                    Handshake.STATUS_UNKNOWN_PEER -> throw UnknownPeerException()
                    Handshake.STATUS_BUSY -> throw BusyException()
                    else -> throw NetException("statut ${sh.code}")
                }
                val keys = SessionKeys.derive(cfg.key, Handshake.sessionSalt(halfSalt, sh.salt))
                val sender = Sender(keys.androidToPc)
                val receiver = Receiver(keys.pcToAndroid)
                keys.zeroize()
                val c = PeerConnection(s, input, out, sender, receiver, peer)
                if (pair) {
                    sender.send(out, FrameType.PAIR_ACK, Handshake.encodePairAck(cfg.token!!, self))
                    val m = receiver.receive(input)
                    if (m.type != FrameType.PAIR_ACK || m.payload.size != 1) throw UnexpectedFrameException()
                    when (m.payload[0].toInt()) {
                        Handshake.PAIR_OK -> {}
                        Handshake.PAIR_BAD_TOKEN -> throw BadTokenException()
                        else -> throw PairingRefusedException()
                    }
                } else {
                    sender.send(out, FrameType.PING, ByteArray(0))
                    val m = receiver.receive(input)
                    if (m.type != FrameType.PING) throw UnexpectedFrameException()
                }
                s.soTimeout = cfg.idleTimeoutMs
                c.start(listener)
                return c
            } catch (e: Exception) {
                try { s.close() } catch (_: Exception) {}
                throw e
            }
        }
    }

    private fun start(listener: Listener) {
        resetPing()
        Thread({ readLoop(listener) }, "elyon-read").apply { isDaemon = true }.start()
    }

    private fun readLoop(listener: Listener) {
        var cause: Exception? = null
        try {
            while (!closed.get()) {
                val m = receiver.receive(input) // SO_TIMEOUT = inactivite maximale
                when (m.type) {
                    FrameType.PING -> {}
                    FrameType.CLOSE -> throw NetException("ferme par le PC")
                    FrameType.PAIR_ACK -> throw UnexpectedFrameException()
                    else -> listener.onMessage(this, m)
                }
            }
        } catch (e: Exception) {
            cause = e
        }
        shutdown(sendClose = false)
        listener.onClosed(this, if (closed.get() && cause !is NetException) null else cause)
    }

    /** Envoie un message applicatif (CLIP_*, FILE_*). PAIR_ACK, PING et CLOSE sont reserves. */
    fun send(type: Int, payload: ByteArray) {
        if (type == FrameType.PAIR_ACK || type == FrameType.PING || type == FrameType.CLOSE) throw UnexpectedFrameException()
        sendRaw(type, payload)
    }

    private fun sendRaw(type: Int, payload: ByteArray) {
        if (closed.get()) throw IOException("net: connexion fermee")
        try {
            sender.send(out, type, payload)
        } catch (e: IOException) {
            shutdown(sendClose = false)
            throw e
        }
        resetPing()
    }

    private fun resetPing() {
        if (closed.get()) return
        synchronized(this) {
            pingTask?.cancel(false)
            pingTask = try {
                timer.schedule({
                    try { sendRaw(FrameType.PING, ByteArray(0)) } catch (_: Exception) {}
                }, pingIntervalMs, TimeUnit.MILLISECONDS)
            } catch (_: Exception) { null }
        }
    }

    val isOpen: Boolean get() = !closed.get()

    /** Fermeture propre : CLOSE (1 s au plus) puis fermeture du socket. */
    fun close() = shutdown(sendClose = true)

    private fun shutdown(sendClose: Boolean) {
        if (!closed.compareAndSet(false, true)) return
        pingTask?.cancel(false)
        timer.shutdownNow()
        if (sendClose) {
            try {
                socket.soTimeout = 1000
                sender.send(out, FrameType.CLOSE, ByteArray(0))
            } catch (_: Exception) {}
        }
        try { socket.close() } catch (_: Exception) {}
    }
}
