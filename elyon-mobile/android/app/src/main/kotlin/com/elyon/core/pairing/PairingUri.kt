package com.elyon.core.pairing

import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.util.Base64

class InvalidUriException(why: String) : IllegalArgumentException("pairing: URI invalide : $why")

/** Contenu du QR code d'appairage (docs/modules/pairing.md). */
class PairingOffer(
    val ip: String,
    val port: Int,
    val deviceUuid: String,
    val key: ByteArray,
    val token: ByteArray,
) {
    fun toUri(): String {
        val enc = Base64.getUrlEncoder().withoutPadding()
        val ipEsc = ip.replace(":", "%3A")
        return "elyon://pair?v=1&ip=$ipEsc&port=$port&uuid=${deviceUuid.lowercase()}" +
            "&key=${enc.encodeToString(key)}&token=${enc.encodeToString(token)}"
    }

    fun zeroize() {
        key.fill(0)
        token.fill(0)
    }
}

/**
 * Lecture stricte de l'URI, identique a pairing.ParseURI (Go) : schema et hote
 * exacts, ni chemin, ni fragment, ni identifiants, aucun parametre inconnu ou
 * duplique, ASCII imprimable sans espace, 512 caracteres au plus. Toute URI
 * invalide est refusee en entier (vecteurs docs/testvectors/pairing-uri-vectors.json).
 */
object PairingUri {
    const val MAX_LEN = 512
    const val KEY_SIZE = 32
    const val TOKEN_SIZE = 16
    private const val PREFIX = "elyon://pair?"
    private val uuidRe = Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
    private val ipv4Re = Regex("^(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])(\\.(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])){3}$")
    private val allowed = setOf("v", "ip", "port", "uuid", "key", "token")

    fun parse(s: String): PairingOffer {
        fun bad(why: String): Nothing = throw InvalidUriException(why)
        if (s.isEmpty() || s.length > MAX_LEN) bad("longueur")
        for (c in s) if (c.code <= 0x20 || c.code >= 0x7f) bad("caractere interdit")
        // Le schema est insensible a la casse (comme url.Parse) ; l'hote ne l'est pas.
        val schemeEnd = s.indexOf("://")
        if (schemeEnd < 0 || !s.substring(0, schemeEnd).equals("elyon", ignoreCase = true)) bad("schema ou hote")
        val rest = "elyon" + s.substring(schemeEnd)
        if (!rest.startsWith(PREFIX) || rest.contains('#')) bad("schema ou hote")
        val query = rest.substring(PREFIX.length)

        val params = HashMap<String, String>()
        for (part in query.split('&')) {
            if (part.isEmpty()) continue
            if (part.contains(';')) bad("parametres")
            val eq = part.indexOf('=')
            val k = unescape(if (eq < 0) part else part.substring(0, eq)) ?: bad("parametres")
            val v = unescape(if (eq < 0) "" else part.substring(eq + 1)) ?: bad("parametres")
            if (k.isEmpty()) continue
            if (k !in allowed) bad("parametre inconnu")
            if (params.containsKey(k)) bad("parametre duplique")
            params[k] = v
        }
        for (k in allowed) if (!params.containsKey(k)) bad("parametre manquant : $k")
        if (params["v"] != "1") bad("version")

        val ip = canonicalIp(params["ip"]!!) ?: bad("adresse IP")
        val portStr = params["port"]!!
        if (portStr.isEmpty() || portStr.any { it !in '0'..'9' }) bad("port")
        val port = portStr.toIntOrNull() ?: bad("port")
        if (port < 1024 || port > 65535 || port.toString() != portStr) bad("port")
        val uuid = params["uuid"]!!
        if (!uuidRe.matches(uuid)) bad("uuid")
        val key = decodeCanonical(params["key"]!!, KEY_SIZE) ?: bad("cle")
        val token = decodeCanonical(params["token"]!!, TOKEN_SIZE) ?: bad("jeton")
        return PairingOffer(ip, port, uuid.lowercase(), key, token)
    }

    private fun decodeCanonical(s: String, size: Int): ByteArray? {
        if (s.contains('=')) return null
        val b = try {
            Base64.getUrlDecoder().decode(s)
        } catch (e: IllegalArgumentException) {
            return null
        }
        if (b.size != size) return null
        if (Base64.getUrlEncoder().withoutPadding().encodeToString(b) != s) return null
        return b
    }

    /** Decodage « %XX » et « + » comme url.QueryUnescape ; null si l'echappement est invalide. */
    private fun unescape(s: String): String? {
        val out = java.io.ByteArrayOutputStream()
        var i = 0
        while (i < s.length) {
            val c = s[i]
            when {
                c == '%' -> {
                    if (i + 2 >= s.length) return null // il faut deux chiffres apres « % »
                    val h = s.substring(i + 1, i + 3)
                    if (!h.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) return null
                    val v = h.toInt(16)
                    out.write(v)
                    i += 3
                }
                c == '+' -> { out.write(' '.code); i++ }
                else -> { out.write(c.code); i++ }
            }
        }
        return String(out.toByteArray(), Charsets.UTF_8)
    }

    /** Adresse IP litterale (jamais de resolution DNS), sous forme canonique comme net.IP.String. */
    fun canonicalIp(s: String): String? {
        if (ipv4Re.matches(s)) return s
        if (!s.contains(':') || s.contains('%') || s.any { !(it.isLetterOrDigit() || it == ':' || it == '.') }) return null
        val addr = try {
            InetAddress.getByName(s) // litteral IPv6 : analyse locale, sans DNS
        } catch (e: Exception) {
            return null
        }
        return when (addr) {
            is Inet4Address -> addr.hostAddress
            is Inet6Address -> compressV6(addr.address)
            else -> null
        }
    }

    /** Forme RFC 5952 : minuscules, plus longue suite de zeros (2 groupes ou plus) remplacee par « :: ». */
    private fun compressV6(b: ByteArray): String {
        val g = IntArray(8) { ((b[2 * it].toInt() and 0xff) shl 8) or (b[2 * it + 1].toInt() and 0xff) }
        var bestStart = -1
        var bestLen = 0
        var i = 0
        while (i < 8) {
            if (g[i] == 0) {
                var j = i
                while (j < 8 && g[j] == 0) j++
                if (j - i > bestLen) { bestStart = i; bestLen = j - i }
                i = j
            } else i++
        }
        if (bestLen < 2) bestStart = -1
        val sb = StringBuilder()
        i = 0
        while (i < 8) {
            if (i == bestStart) {
                sb.append("::")
                i += bestLen
                continue
            }
            if (sb.isNotEmpty() && !sb.endsWith(":")) sb.append(':')
            sb.append(Integer.toHexString(g[i]))
            i++
        }
        return sb.toString()
    }
}
