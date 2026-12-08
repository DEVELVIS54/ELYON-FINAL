package com.elyon.service

import android.content.Context

/**
 * Reglages du telephone (preferences privees, rien de secret). Memes notions
 * que les parametres du PC (cahier des charges 7) qui ont un sens sur Android.
 */
class Settings(context: Context) {
    private val p = context.applicationContext.getSharedPreferences("elyon_settings", Context.MODE_PRIVATE)

    /** both, pc-to-phone, phone-to-pc */
    var direction: String
        get() = p.getString("direction", "both")!!
        set(v) { require(v in setOf("both", "pc-to-phone", "phone-to-pc")); p.edit().putString("direction", v).apply() }

    var richText: Boolean
        get() = p.getBoolean("rich_text", true)
        set(v) { p.edit().putBoolean("rich_text", v).apply() }

    /** 15m, 1h, session */
    var historyTtl: String
        get() = p.getString("history_ttl", "1h")!!
        set(v) { require(v in setOf("15m", "1h", "session")); p.edit().putString("history_ttl", v).apply() }

    /** Octets ; 0 = toujours demander. */
    var autoAcceptMaxBytes: Long
        get() = p.getLong("auto_accept_max_bytes", 10L shl 20)
        set(v) { require(v in 0..(1L shl 30)); p.edit().putLong("auto_accept_max_bytes", v).apply() }

    /** Notifications sans contenu sur l'ecran verrouille. */
    var discreetNotifications: Boolean
        get() = p.getBoolean("discreet", true)
        set(v) { p.edit().putBoolean("discreet", v).apply() }

    val historyTtlMs: Long
        get() = when (historyTtl) {
            "15m" -> 15 * 60_000L
            "session" -> 0L
            else -> 60 * 60_000L
        }

    fun toMap(): Map<String, Any> = mapOf(
        "direction" to direction,
        "rich_text" to richText,
        "history_ttl" to historyTtl,
        "auto_accept_max_bytes" to autoAcceptMaxBytes,
        "discreet_notifications" to discreetNotifications,
    )

    /** Applique les valeurs connues ; refuse toute valeur invalide sans rien changer. */
    fun update(m: Map<*, *>) {
        val d = m["direction"] as? String ?: direction
        val r = m["rich_text"] as? Boolean ?: richText
        val t = m["history_ttl"] as? String ?: historyTtl
        val a = (m["auto_accept_max_bytes"] as? Number)?.toLong() ?: autoAcceptMaxBytes
        val n = m["discreet_notifications"] as? Boolean ?: discreetNotifications
        require(d in setOf("both", "pc-to-phone", "phone-to-pc")) { "sens inconnu" }
        require(t in setOf("15m", "1h", "session")) { "duree inconnue" }
        require(a in 0..(1L shl 30)) { "seuil hors limites" }
        direction = d; richText = r; historyTtl = t; autoAcceptMaxBytes = a; discreetNotifications = n
    }
}
