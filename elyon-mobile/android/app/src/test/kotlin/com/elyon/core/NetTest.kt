package com.elyon.core

import com.elyon.core.crypto.Bytes
import com.elyon.core.crypto.SessionKeys
import com.elyon.core.net.BadTokenException
import com.elyon.core.net.DialConfig
import com.elyon.core.net.Handshake
import com.elyon.core.net.NetException
import com.elyon.core.net.PeerConnection
import com.elyon.core.net.PeerMismatchException
import com.elyon.core.net.Reconnector
import com.elyon.core.net.UnknownPeerException
import com.elyon.core.protocol.FrameType
import com.elyon.core.protocol.Message
import com.elyon.core.protocol.Receiver
import com.elyon.core.protocol.Sender
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.BufferedOutputStream
import java.io.DataInputStream
import java.io.File
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.random.Random

class NetTest {
    private val pcUuid = "123e4567-e89b-12d3-a456-426614174000"
    private val phoneUuid = "9b2c1d3e-4f56-4a78-8b9c-0d1e2f3a4b5c"
    private val key = ByteArray(32) { it.toByte() }
    private val token = ByteArray(16) { (0x40 + it).toByte() }

    @Test
    fun handshakeVectors() {
        val dir = System.getProperty("elyon.vectors") ?: "../../../docs/testvectors"
        val v = JSONObject(File(dir, "net-handshake-vectors.json").readText())
        val hellos = v.getJSONArray("hellos")
        for (i in 0 until hellos.length()) {
            val h = hellos.getJSONObject(i)
            val b = Handshake.encodeHello(Handshake.Hello(h.getInt("code"), h.getString("uuid"), Bytes.unhex(h.getString("salt"))))
            assertEquals(h.getString("name"), h.getString("bytes"), Bytes.hex(b))
            val p = Handshake.parseHello(b)
            assertEquals(h.getString("uuid"), p.uuid)
            assertEquals(h.getInt("code"), p.code)
        }
        val salt = Handshake.sessionSalt(Bytes.unhex(v.getString("phone_half_salt")), Bytes.unhex(v.getString("pc_half_salt")))
        assertEquals(v.getString("session_salt"), Bytes.hex(salt))
        val keys = SessionKeys.derive(Bytes.unhex(v.getString("k_master")), salt)
        assertEquals(v.getString("key_pc_to_android"), Bytes.hex(keys.pcToAndroid))
        assertEquals(v.getString("key_android_to_pc"), Bytes.hex(keys.androidToPc))
        assertEquals(v.getString("pair_ack_payload"),
            Bytes.hex(Handshake.encodePairAck(Bytes.unhex(v.getString("token")), v.getString("phone_uuid"))))
        assertEquals(v.getString("mdns_id"), Handshake.mdnsId(v.getString("pc_uuid")))
        assertEquals(phoneUuid, Handshake.normalizeUuid(phoneUuid.uppercase()))
        for (bad in listOf(ByteArray(35), ByteArray(36))) {
            try {
                Handshake.parseHello(bad)
                fail("HELLO invalide accepte")
            } catch (e: NetException) {
            }
        }
    }

    /** Faux PC : poignee de main cote serveur, puis renvoie chaque message recu. */
    private class FakePc(
        val pcUuid: String,
        val key: ByteArray,
        val token: ByteArray?,
        val status: Int = Handshake.STATUS_OK,
        val announceUuid: String = pcUuid,
    ) : AutoCloseable {
        val server = ServerSocket(0)
        val port get() = server.localPort
        val received = LinkedBlockingQueue<Message>()
        val pairedWith = LinkedBlockingQueue<String>()

        init {
            Thread {
                try {
                    while (true) {
                        val s = server.accept()
                        Thread { serve(s) }.apply { isDaemon = true }.start()
                    }
                } catch (_: Exception) {}
            }.apply { isDaemon = true }.start()
        }

        private fun serve(s: java.net.Socket) {
            s.use {
                val input = DataInputStream(s.getInputStream())
                val out = BufferedOutputStream(s.getOutputStream())
                val hello = Handshake.readHello(input)
                val half = ByteArray(16) { 0x33 }
                Handshake.writeHello(out, Handshake.Hello(status, announceUuid, if (status == 0) half else ByteArray(16)))
                if (status != 0) return
                val keys = SessionKeys.derive(key, Handshake.sessionSalt(hello.salt, half))
                val tx = Sender(keys.pcToAndroid)
                val rx = Receiver(keys.androidToPc)
                val first = rx.receive(input)
                if (hello.code == Handshake.MODE_PAIR) {
                    val ok = first.type == FrameType.PAIR_ACK && first.payload.copyOfRange(0, 16).contentEquals(token)
                    tx.send(out, FrameType.PAIR_ACK, byteArrayOf(if (ok) 0 else 1))
                    if (!ok) return
                    pairedWith.offer(Handshake.uuidFromBytes(first.payload.copyOfRange(16, 32)))
                } else {
                    tx.send(out, FrameType.PING, ByteArray(0))
                }
                while (true) {
                    val m = rx.receive(input)
                    if (m.type == FrameType.CLOSE) return
                    if (m.type == FrameType.PING) continue
                    received.offer(m)
                    tx.send(out, m.type, m.payload) // echo
                }
            }
        }

        override fun close() = server.close()
    }

    private class Collect : PeerConnection.Listener {
        val messages = LinkedBlockingQueue<Message>()
        val closed = CountDownLatch(1)
        override fun onMessage(conn: PeerConnection, m: Message) { messages.offer(m) }
        override fun onClosed(conn: PeerConnection, cause: Exception?) = closed.countDown()
    }

    @Test
    fun pairThenResumeAndExchange() {
        FakePc(pcUuid, key, token).use { pc ->
            val l = Collect()
            val c = PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, key, token), l)
            assertEquals(phoneUuid, pc.pairedWith.poll(2, TimeUnit.SECONDS))
            c.send(FrameType.CLIP_TEXT, "bonjour".toByteArray())
            assertEquals("bonjour", String(pc.received.poll(2, TimeUnit.SECONDS)!!.payload))
            assertEquals("bonjour", String(l.messages.poll(2, TimeUnit.SECONDS)!!.payload))
            c.close()
            assertTrue(l.closed.await(2, TimeUnit.SECONDS))

            val l2 = Collect()
            val r = PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, key), l2)
            r.send(FrameType.CLIP_TEXT, "reprise".toByteArray())
            assertEquals("reprise", String(l2.messages.poll(2, TimeUnit.SECONDS)!!.payload))
            try {
                r.send(FrameType.PING, ByteArray(0))
                fail("PING reserve accepte")
            } catch (e: NetException) {
            }
            r.close()
        }
    }

    @Test
    fun refusals() {
        FakePc(pcUuid, key, token).use { pc ->
            expect<BadTokenException> {
                PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, key, ByteArray(16)), Collect())
            }
            // Mauvaise K_master : le PC ne peut pas dechiffrer, la connexion tombe.
            expect<Exception> {
                PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, ByteArray(32) { 9 }, token, handshakeTimeoutMs = 2000), Collect())
            }
        }
        FakePc(pcUuid, key, null, status = Handshake.STATUS_UNKNOWN_PEER).use { pc ->
            val e = expect<UnknownPeerException> {
                PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, key), Collect())
            }
            assertTrue("desappairage = erreur permanente", e.permanent)
        }
        FakePc(pcUuid, key, null, announceUuid = phoneUuid).use { pc ->
            expect<PeerMismatchException> {
                PeerConnection.dial("127.0.0.1", pc.port, DialConfig(phoneUuid, pcUuid, key), Collect())
            }
        }
    }

    @Test
    fun reconnectorOrderAndBackoff() {
        val r = Reconnector({ throw NetException("x") }, null, pcUuid, null, NoEvents, random = Random(1))
        for (a in 0..10) {
            val d = r.delayFor(a)
            val base = minOf(1000L shl a, 30_000L)
            assertTrue("tentative $a : $d ms", d in (base * 0.8).toLong()..(base * 1.2).toLong())
        }

        // Derniere adresse d'abord, puis mDNS ; arret sur erreur permanente.
        val tried = LinkedBlockingQueue<InetSocketAddress>()
        val last = InetSocketAddress("10.0.0.1", 41234)
        val viaMdns = InetSocketAddress("10.0.0.2", 41234)
        val failed = CountDownLatch(1)
        val rec = Reconnector({ addr ->
            tried.offer(addr)
            if (addr == viaMdns) throw UnknownPeerException() else throw NetException("injoignable")
        }, { _, _ -> listOf(viaMdns) }, pcUuid, last, object : Reconnector.Events by NoEvents {
            override fun onPermanentFailure(e: NetException) = failed.countDown()
        })
        rec.start()
        assertTrue(failed.await(3, TimeUnit.SECONDS))
        assertEquals(last, tried.poll())
        assertEquals(viaMdns, tried.poll())
        rec.stop()
    }

    private object NoEvents : Reconnector.Events {
        override fun onConnecting(address: InetSocketAddress) {}
        override fun onConnected(conn: PeerConnection, address: InetSocketAddress) {}
        override fun onWaiting(delayMs: Long, lastError: Exception?) {}
        override fun onPermanentFailure(e: NetException) {}
    }

    private inline fun <reified T : Exception> expect(block: () -> Unit): T {
        try {
            block()
        } catch (e: Exception) {
            if (e is T) return e
            throw AssertionError("${T::class.simpleName} attendue, obtenu $e", e)
        }
        throw AssertionError("${T::class.simpleName} attendue")
    }
}
