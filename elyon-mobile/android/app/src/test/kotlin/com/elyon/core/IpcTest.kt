package com.elyon.core

import com.elyon.ipc.CoreIpc
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Encodage des valeurs echangees entre l'interface et le coeur. */
class IpcTest {
    @Test
    fun roundTripState() {
        val state = mapOf(
            "version" to "0.6.0",
            "paired" to true,
            "error" to null,
            "history" to listOf(
                mapOf("id" to "a1", "size" to 12, "time_ms" to 1_765_000_000_000L, "preview" to "é \"€\" \n<b>"),
            ),
            "transfers" to emptyList<Any>(),
            "settings" to mapOf("auto_accept_max_bytes" to (10L shl 20), "rich_text" to false),
        )
        val back = CoreIpc.decode(CoreIpc.encode(state)) as Map<*, *>
        assertEquals("0.6.0", back["version"])
        assertEquals(true, back["paired"])
        assertNull(back["error"])
        assertEquals(true, back.containsKey("error"))
        val h = (back["history"] as List<*>)[0] as Map<*, *>
        assertEquals("é \"€\" \n<b>", h["preview"])
        assertEquals(12L, (h["size"] as Number).toLong())
        assertEquals(1_765_000_000_000L, (h["time_ms"] as Number).toLong())
        assertEquals(emptyList<Any>(), back["transfers"])
        val st = back["settings"] as Map<*, *>
        assertEquals(10L shl 20, (st["auto_accept_max_bytes"] as Number).toLong())
        assertEquals(false, st["rich_text"])
    }

    @Test
    fun scalarsAndNull() {
        assertNull(CoreIpc.decode(CoreIpc.encode(null)))
        assertNull(CoreIpc.decode(null))
        assertEquals("PC non connecté.", CoreIpc.decode(CoreIpc.encode("PC non connecté.")))
        assertEquals(true, CoreIpc.decode(CoreIpc.encode(true)))
    }
}
