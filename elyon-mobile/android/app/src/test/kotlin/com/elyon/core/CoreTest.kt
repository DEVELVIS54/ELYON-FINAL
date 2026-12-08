package com.elyon.core

import com.elyon.core.history.History
import com.elyon.core.protocol.FrameType
import com.elyon.core.transfer.TransferFrames
import com.elyon.core.transfer.TransferManager
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

class CoreTest {
    // ---- Historique ------------------------------------------------------

    @Test
    fun historyLimitsDedupAndWipe() {
        var now = 1_000L
        var changes = 0
        val h = History(maxItems = 3, maxItemBytes = 10, maxTotalBytes = 20, ttlMs = 0, clock = { now }, onChange = { changes++ })
        assertTrue(h.add("a", History.Origin.PC, "un", null))
        assertTrue(h.add("b", History.Origin.PHONE, "deux", null))
        assertTrue(h.add("c", History.Origin.PC, "trois", null))
        val oldest = h.list().last()
        assertTrue(h.add("d", History.Origin.PC, "quatre", null))
        assertEquals(listOf("d", "c", "b"), h.list().map { it.id })
        assertTrue("element evince efface", oldest.text().all { it == '\u0000' })
        assertFalse("trop grand", h.add("e", History.Origin.PC, "x".repeat(11), null))
        assertFalse("vide", h.add("f", History.Origin.PC, "", null))
        // Meme contenu : remplace l'ancien et passe en tete.
        assertTrue(h.add("g", History.Origin.PHONE, "trois", null))
        assertEquals(listOf("g", "d", "b"), h.list().map { it.id })
        assertTrue(h.remove("d"))
        assertFalse(h.remove("d"))
        h.clear()
        assertEquals(0, h.list().size)
        assertTrue(changes > 0)
    }

    @Test
    fun historyExpiry() {
        var now = 0L
        val h = History(ttlMs = 1000, clock = { now })
        h.add("a", History.Origin.PC, "vieux", null)
        now = 600
        h.add("b", History.Origin.PC, "recent", "<b>recent</b>")
        assertEquals(1000, h.expiresAt(h.list().last()))
        now = 1000
        assertEquals(listOf("b"), h.list().map { it.id })
        h.ttlMs = 0 // jusqu'a la fermeture
        now = 100_000
        assertEquals(1, h.list().size)
        assertEquals("<b>recent</b>", h.list()[0].html())
        h.close()
    }

    // ---- Transferts ------------------------------------------------------

    private class MemSink : TransferManager.FileSink {
        val files = ConcurrentHashMap<String, ByteArray>()
        val aborted = LinkedBlockingQueue<String>()
        override fun create(name: String, size: Long) = object : TransferManager.Target {
            override val out = ByteArrayOutputStream()
            override fun commit(): String { files[name] = out.toByteArray(); return "Download/Elyon/$name" }
            override fun abort() { aborted.offer(name) }
        }
    }

    private class Ev(val answer: Boolean = true) : TransferManager.Events {
        val received = LinkedBlockingQueue<String>()
        val sent = LinkedBlockingQueue<String>()
        val failed = LinkedBlockingQueue<Int>()
        override fun askAccept(id: String, name: String, size: Long, reply: (Boolean) -> Unit) = reply(answer)
        override fun onProgress(id: String, name: String, done: Long, total: Long, incoming: Boolean) {}
        override fun onReceived(id: String, name: String, location: String, size: Long) { received.offer(name) }
        override fun onSent(id: String, name: String, size: Long) { sent.offer(name) }
        override fun onFailed(id: String, name: String, reason: Int, incoming: Boolean) { failed.offer(reason) }
    }

    /** Deux gestionnaires relies dos a dos ; tamper peut alterer les trames. */
    private fun pair(
        rxEvents: Ev,
        autoAccept: Long = 10L shl 20,
        tamper: (Int, ByteArray) -> ByteArray = { _, p -> p },
    ): Triple<TransferManager, MemSink, Ev> {
        val sinkRx = MemSink()
        val txEvents = Ev()
        lateinit var tx: TransferManager
        lateinit var rx: TransferManager
        val lock = Any()
        rx = TransferManager(sinkRx, rxEvents, { t, p -> Thread { synchronized(lock) { tx.handle(t, p) } }.start() }, autoAccept)
        tx = TransferManager(MemSink(), txEvents, { t, p -> synchronized(lock) { rx.handle(t, tamper(t, p)) } })
        return Triple(tx, sinkRx, txEvents)
    }

    @Test
    fun transferRoundTrip() {
        val data = ByteArray(700_000) { (it * 31).toByte() } // 3 blocs
        val rxEv = Ev()
        val (tx, sink, txEv) = pair(rxEv)
        assertTrue(tx.sendFile("../photo.jpg", data.size.toLong()) { ByteArrayInputStream(data) })
        assertEquals("photo.jpg", rxEv.received.poll(2, TimeUnit.SECONDS))
        assertArrayEquals(data, sink.files["photo.jpg"])
        assertEquals("photo.jpg", txEv.sent.poll(1, TimeUnit.SECONDS))

        assertTrue(tx.sendFile("vide.bin", 0) { ByteArrayInputStream(ByteArray(0)) })
        assertEquals("vide.bin", rxEv.received.poll(2, TimeUnit.SECONDS))
    }

    @Test
    fun transferRefusedAndCorrupted() {
        val (tx, _, txEv) = pair(Ev(answer = false), autoAccept = 0)
        assertFalse(tx.sendFile("a.txt", 3) { ByteArrayInputStream(byteArrayOf(1, 2, 3)) })
        assertEquals(TransferFrames.Reason.REFUSED, txEv.failed.poll(1, TimeUnit.SECONDS))

        // Un octet altere dans un bloc : l'empreinte ne correspond plus, rien n'est enregistre.
        val rxEv = Ev()
        val (tx2, sink2, _) = pair(rxEv, tamper = { t, p ->
            if (t == FrameType.FILE_BLOCK) p.copyOf().also { it[it.size - 1] = (it[it.size - 1] + 1).toByte() } else p
        })
        tx2.sendFile("b.txt", 4) { ByteArrayInputStream(byteArrayOf(1, 2, 3, 4)) }
        assertEquals(TransferFrames.Reason.CORRUPT, rxEv.failed.poll(2, TimeUnit.SECONDS))
        assertEquals("b.txt", sink2.aborted.poll(1, TimeUnit.SECONDS))
        assertTrue(sink2.files.isEmpty())
    }

    @Test
    fun transferBusyLimit() {
        val cancels = LinkedBlockingQueue<Int>()
        val rx = TransferManager(MemSink(), object : TransferManager.Events by Ev() {
            override fun askAccept(id: String, name: String, size: Long, reply: (Boolean) -> Unit) {} // en attente
        }, { t, p -> if (t == FrameType.FILE_CANCEL) cancels.offer(TransferFrames.parseCancel(p).reason) }, autoAcceptMaxBytes = 0)
        repeat(5) { i ->
            val id = ByteArray(16) { i.toByte() }
            rx.handle(FrameType.FILE_OFFER, TransferFrames.encodeOffer(TransferFrames.Offer(id, 10, "f$i")))
        }
        assertEquals(TransferFrames.Reason.BUSY, cancels.poll(1, TimeUnit.SECONDS))
        rx.close()
    }
}
