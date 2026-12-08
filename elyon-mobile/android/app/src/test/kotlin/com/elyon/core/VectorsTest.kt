package com.elyon.core

import com.elyon.core.clip.ClipPayload
import com.elyon.core.crypto.AesGcm
import com.elyon.core.crypto.Bytes
import com.elyon.core.crypto.Hkdf
import com.elyon.core.pairing.InvalidUriException
import com.elyon.core.pairing.PairingUri
import com.elyon.core.protocol.Frame
import com.elyon.core.protocol.ProtocolException
import com.elyon.core.protocol.Receiver
import com.elyon.core.protocol.Sender
import com.elyon.core.transfer.TransferFrames
import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File

/** Vecteurs partages avec le Go (docs/testvectors) : memes octets des deux cotes. */
class VectorsTest {
    private fun vectors(name: String): JSONObject {
        val dir = System.getProperty("elyon.vectors") ?: "../../../docs/testvectors"
        return JSONObject(File(dir, name).readText())
    }

    private fun hex(s: String) = Bytes.unhex(s)

    @Test
    fun aesGcmAndHkdf() {
        val v = vectors("aes-gcm-vectors.json")
        val a = v.getJSONArray("aes256gcm").getJSONObject(0)
        val ct = AesGcm(hex(a.getString("key"))).seal(hex(a.getString("nonce")), hex(a.getString("plaintext")), hex(a.getString("aad")))
        assertEquals(a.getString("ciphertext") + a.getString("tag"), Bytes.hex(ct))
        val pt = AesGcm(hex(a.getString("key"))).open(hex(a.getString("nonce")), ct, hex(a.getString("aad")))
        assertEquals(a.getString("plaintext"), Bytes.hex(pt))
        ct[3] = (ct[3].toInt() xor 1).toByte()
        try {
            AesGcm(hex(a.getString("key"))).open(hex(a.getString("nonce")), ct, hex(a.getString("aad")))
            fail("chiffre altere accepte")
        } catch (e: com.elyon.core.crypto.AuthException) {
        }

        val h = v.getJSONArray("hkdf_sha256").getJSONObject(0)
        val okm = Hkdf.derive(hex(h.getString("ikm")), hex(h.getString("salt")), hex(h.getString("info")), h.getInt("length"))
        assertEquals(h.getString("okm"), Bytes.hex(okm))
    }

    @Test
    fun frames() {
        val v = vectors("frame-vectors.json")
        val key = hex(v.getString("key"))
        val frames = v.getJSONArray("frames")
        val aead = AesGcm(key)
        for (i in 0 until frames.length()) {
            val f = frames.getJSONObject(i)
            val got = Frame.seal(aead, hex(f.getString("nonce")), f.getInt("frame_type"), f.getLong("seq"),
                f.getLong("timestamp_ms"), hex(f.getString("payload")))
            assertEquals(f.getString("name"), f.getString("frame"), Bytes.hex(got))
        }
        // Recepteur : accepte dans l'ordre, refuse le rejeu et les trames modifiees.
        val f0 = hex(frames.getJSONObject(0).getString("frame"))
        val f1 = hex(frames.getJSONObject(1).getString("frame"))
        val rx = Receiver(key, 30_000) { 1_700_000_000_200 }
        assertEquals("426f6e6a6f757220456c796f6e", Bytes.hex(rx.open(f0).payload))
        assertEquals(0x30, rx.open(f1).type)
        expectProtocolError { rx.open(f1) } // rejeu
        val rx2 = Receiver(key, 30_000) { 1_700_000_000_200 }
        for (pos in listOf(3, 10, 22, 30, f0.size - 1)) {
            val bad = f0.copyOf()
            bad[pos] = (bad[pos].toInt() xor 0x01).toByte()
            try {
                rx2.open(bad)
                fail("trame alteree a l'octet $pos acceptee")
            } catch (e: Exception) {
            }
        }
        assertEquals(0x10, rx2.open(f0).type) // l'etat n'a pas avance
        val late = Receiver(key, 30_000) { 1_700_000_031_000 }
        expectProtocolError { late.open(f0) } // hors fenetre de 30 s
    }

    @Test
    fun senderReceiverRoundTrip() {
        val key = ByteArray(32) { it.toByte() }
        val tx = Sender(key)
        val rx = Receiver(key)
        for (i in 1..300) {
            val m = rx.open(tx.seal(0x10, "message $i".toByteArray()))
            assertEquals(i.toLong(), m.seq)
            assertEquals("message $i", String(m.payload))
        }
        val big = ByteArray(Frame.MAX_PAYLOAD) { 7 }
        assertEquals(Frame.MAX_PAYLOAD, rx.open(tx.seal(0x10, big)).payload.size)
        expectProtocolError { tx.seal(0x10, ByteArray(Frame.MAX_PAYLOAD + 1)) }
        expectProtocolError { tx.seal(0x42, ByteArray(1)) }
    }

    @Test
    fun clipPayloads() {
        val v = vectors("clip-payload-vectors.json").getJSONArray("payloads")
        for (i in 0 until v.length()) {
            val p = v.getJSONObject(i)
            val html = p.getString("html").ifEmpty { null }
            val enc = ClipPayload.encode(p.getString("text"), html)
            assertEquals(p.getString("name"), p.getInt("frame_type"), enc.frameType)
            assertEquals(p.getString("name"), p.getString("payload"), Bytes.hex(enc.payload))
            val dec = ClipPayload.decode(enc.frameType, enc.payload)
            assertEquals(p.getString("text"), dec.text)
            assertEquals(html, dec.html)
        }
        for (bad in listOf("", "00000005616263")) {
            try {
                ClipPayload.decode(if (bad.isEmpty()) 0x10 else 0x11, hex(bad))
                fail("contenu invalide accepte : $bad")
            } catch (e: ClipPayload.BadPayloadException) {
            }
        }
        // Le HTML recu est reassaini.
        val rich = ClipPayload.encode("x", "<b>x</b><script>alert(1)</script>")
        assertEquals("<b>x</b>", ClipPayload.decode(rich.frameType, rich.payload).html)
    }

    @Test
    fun pairingUris() {
        val v = vectors("pairing-uri-vectors.json")
        val valid = v.getJSONArray("valid")
        for (i in 0 until valid.length()) {
            val c = valid.getJSONObject(i)
            val o = PairingUri.parse(c.getString("uri"))
            assertEquals(c.getString("name"), c.getString("ip"), o.ip)
            assertEquals(c.getInt("port"), o.port)
            assertEquals(c.getString("uuid"), o.deviceUuid)
            assertEquals(c.getString("key_hex"), Bytes.hex(o.key))
            assertEquals(c.getString("token_hex"), Bytes.hex(o.token))
            assertEquals(c.getString("canonical_uri"), o.toUri())
        }
        val invalid = v.getJSONArray("invalid")
        for (i in 0 until invalid.length()) {
            val c = invalid.getJSONObject(i)
            try {
                PairingUri.parse(c.getString("uri"))
                fail("URI invalide acceptee : ${c.getString("name")}")
            } catch (e: InvalidUriException) {
            }
        }
        assertTrue(invalid.length() >= 21)
        assertNull(PairingUri.canonicalIp("exemple.com")) // jamais de resolution DNS
        assertEquals("fe80::1", PairingUri.canonicalIp("FE80:0:0:0:0:0:0:1"))
        assertEquals("2001:db8::1:0:0:1", PairingUri.canonicalIp("2001:db8:0:0:1:0:0:1"))
    }

    @Test
    fun transferFrames() {
        val v = vectors("transfer-vectors.json")
        val id = hex(v.getString("id"))
        val frames = v.getJSONArray("frames")
        for (i in 0 until frames.length()) {
            val f = frames.getJSONObject(i)
            val want = f.getString("payload")
            val got = when (f.getInt("frame_type")) {
                0x20 -> TransferFrames.encodeOffer(TransferFrames.Offer(id, f.getLong("size"), f.getString("file_name")))
                0x23 -> TransferFrames.encodeId(id)
                0x21 -> TransferFrames.encodeBlock(id, f.getLong("offset"), hex(f.getString("data")))
                0x22 -> TransferFrames.encodeEnd(id, hex(f.getString("sha256")))
                0x24 -> TransferFrames.encodeCancel(id, f.getInt("reason"))
                else -> error("type inconnu")
            }
            assertEquals(f.getString("name"), want, Bytes.hex(got))
            when (f.getInt("frame_type")) {
                0x20 -> {
                    val o = TransferFrames.parseOffer(got)
                    assertEquals(f.getString("file_name"), o.name)
                    assertEquals(f.getLong("size"), o.size)
                }
                0x21 -> assertArrayEquals(hex(f.getString("data")), TransferFrames.parseBlock(got).data)
                0x22 -> assertArrayEquals(hex(f.getString("sha256")), TransferFrames.parseEnd(got).sha256)
                0x24 -> assertEquals(f.getInt("reason"), TransferFrames.parseCancel(got).reason)
            }
        }
        assertEquals("passwd", TransferFrames.safeName("../../etc/passwd"))
        assertEquals("a_b_c.txt", TransferFrames.safeName("a<b>c.txt"))
        assertEquals("fichier", TransferFrames.safeName("..."))
        assertEquals("cache", TransferFrames.safeName(".cache"))
    }

    private fun expectProtocolError(block: () -> Unit) {
        try {
            block()
            fail("erreur de protocole attendue")
        } catch (e: ProtocolException) {
        }
    }
}
