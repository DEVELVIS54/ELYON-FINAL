package com.elyon.core.history

import java.security.MessageDigest
import java.util.Timer
import java.util.TimerTask

/**
 * Historique en memoire vive uniquement (cahier des charges 3.4) : 10 elements
 * au plus, 1 Mio par element, 5 Mio au total ; duree de vie de 15 min, 1 h ou
 * jusqu'a la fermeture ; un seul minuteur programme sur la prochaine echeance
 * (pas de polling). Chaque element retire est ecrase par des zeros. Un element
 * de meme identifiant ou de meme contenu remplace l'ancien.
 */
class History(
    private val maxItems: Int = 10,
    private val maxItemBytes: Int = 1 shl 20,
    private val maxTotalBytes: Int = 5 shl 20,
    ttlMs: Long = 3_600_000,
    private val clock: () -> Long = System::currentTimeMillis,
    private val onChange: () -> Unit = {},
) {
    enum class Origin { PHONE, PC }

    /** Contenu en octets UTF-8, pour pouvoir l'effacer. */
    class Item internal constructor(
        val id: String,
        val origin: Origin,
        internal val text: ByteArray,
        internal val html: ByteArray?,
        val addedAt: Long,
    ) {
        internal val hash: String = digest(text, html)
        val size get() = text.size + (html?.size ?: 0)
        fun text() = String(text, Charsets.UTF_8)
        fun html() = html?.let { String(it, Charsets.UTF_8) }
        internal fun wipe() {
            text.fill(0)
            html?.fill(0)
        }
    }

    @Volatile var ttlMs: Long = ttlMs
        set(v) {
            synchronized(this) {
                field = v
                purgeLocked()
                schedule()
            }
            onChange()
        }

    private val items = ArrayList<Item>() // du plus recent au plus ancien
    private var timer: Timer? = null

    @Synchronized
    fun list(): List<Item> {
        purgeLocked()
        return items.toList()
    }

    fun expiresAt(it: Item): Long = if (ttlMs > 0) it.addedAt + ttlMs else 0

    /** Ajoute un element ; false s'il est vide ou trop grand. */
    fun add(id: String, origin: Origin, text: String, html: String?): Boolean {
        val t = text.toByteArray(Charsets.UTF_8)
        val h = html?.takeIf { it.isNotEmpty() }?.toByteArray(Charsets.UTF_8)
        val size = t.size + (h?.size ?: 0)
        if (size == 0 || size > maxItemBytes || size > maxTotalBytes) {
            t.fill(0); h?.fill(0)
            return false
        }
        synchronized(this) {
            purgeLocked()
            val item = Item(id, origin, t, h, clock())
            items.removeAll { old -> (old.id == id || old.hash == item.hash).also { if (it) old.wipe() } }
            while (items.size >= maxItems || items.sumOf { it.size } + size > maxTotalBytes) {
                if (items.isEmpty()) break
                items.removeAt(items.size - 1).wipe()
            }
            items.add(0, item)
            schedule()
        }
        onChange()
        return true
    }

    fun remove(id: String): Boolean {
        val removed = synchronized(this) {
            val i = items.indexOfFirst { it.id == id }
            if (i < 0) false else { items.removeAt(i).wipe(); schedule(); true }
        }
        if (removed) onChange()
        return removed
    }

    fun clear() {
        synchronized(this) {
            items.forEach { it.wipe() }
            items.clear()
            schedule()
        }
        onChange()
    }

    fun close() {
        synchronized(this) {
            timer?.cancel()
            timer = null
            items.forEach { it.wipe() }
            items.clear()
        }
    }

    private fun purgeLocked(): Boolean {
        if (ttlMs <= 0) return false
        val now = clock()
        var changed = false
        val it = items.iterator()
        while (it.hasNext()) {
            val x = it.next()
            if (x.addedAt + ttlMs <= now) {
                x.wipe()
                it.remove()
                changed = true
            }
        }
        return changed
    }

    /** Un seul minuteur, sur la prochaine expiration. */
    private fun schedule() {
        timer?.cancel()
        timer = null
        if (ttlMs <= 0 || items.isEmpty()) return
        val next = items.minOf { it.addedAt } + ttlMs
        timer = Timer("elyon-history", true).apply {
            schedule(object : TimerTask() {
                override fun run() {
                    val changed = synchronized(this@History) { purgeLocked().also { schedule() } }
                    if (changed) onChange()
                }
            }, maxOf(0, next - clock()) + 50)
        }
    }

    companion object {
        internal fun digest(text: ByteArray, html: ByteArray?): String {
            val md = MessageDigest.getInstance("SHA-256")
            md.update(text)
            if (html != null) { md.update(0); md.update(html) }
            return md.digest().joinToString("") { "%02x".format(it) }
        }
    }
}
