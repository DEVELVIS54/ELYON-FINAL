package com.elyon.ipc

import org.json.JSONArray
import org.json.JSONObject

/**
 * Protocole entre l'interface (processus « :ui », moteur Flutter) et le coeur
 * (processus principal : service, reseau, cryptographie). Les deux processus
 * appartiennent a la meme application ; le service de liaison n'est pas
 * exporte. Les valeurs passent en JSON (cartes, listes, texte, nombres,
 * booleens) ; un fichier choisi passe en descripteur ouvert.
 *
 * Fermer l'interface libere tout le moteur Flutter : le processus du service
 * ne charge jamais Flutter (memoire, cahier des charges 3.7).
 */
object CoreIpc {
    const val MSG_CALL = 1
    const val MSG_RESULT = 2
    const val MSG_SUBSCRIBE = 3
    const val MSG_UNSUBSCRIBE = 4
    const val MSG_STATE = 5

    const val K_METHOD = "m"
    const val K_ARGS = "a"
    const val K_RESULT = "r"
    const val K_FD = "fd"

    /** Encode une valeur (null, texte, nombre, booleen, carte, liste). */
    fun encode(v: Any?): String = JSONArray().put(wrap(v)).toString()

    /** Inverse de [encode] : cartes en LinkedHashMap, listes en ArrayList. */
    fun decode(s: String?): Any? = if (s.isNullOrEmpty()) null else unwrap(JSONArray(s).opt(0))

    private fun wrap(v: Any?): Any = when (v) {
        null -> JSONObject.NULL
        is Map<*, *> -> JSONObject().apply { v.forEach { (k, x) -> put(k.toString(), wrap(x)) } }
        is Iterable<*> -> JSONArray().apply { v.forEach { put(wrap(it)) } }
        is Array<*> -> JSONArray().apply { v.forEach { put(wrap(it)) } }
        is String, is Boolean, is Int, is Long, is Double -> v
        is Number -> v.toLong()
        else -> v.toString()
    }

    private fun unwrap(v: Any?): Any? = when (v) {
        null, JSONObject.NULL -> null
        is JSONObject -> LinkedHashMap<String, Any?>().apply { v.keys().forEach { put(it, unwrap(v.opt(it))) } }
        is JSONArray -> ArrayList<Any?>(v.length()).apply { for (i in 0 until v.length()) add(unwrap(v.opt(i))) }
        else -> v
    }
}
