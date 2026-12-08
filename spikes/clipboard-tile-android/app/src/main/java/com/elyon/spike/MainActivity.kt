package com.elyon.spike

import android.app.Activity
import android.content.ClipboardManager
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.text.InputType
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

/**
 * Ecran de controle du Sprint 0 (sans bibliotheque) : adresse du PC, demarrage
 * du service, mesure de latence, envoi manuel, journal. Les reglages peuvent
 * aussi venir de l'intent (adb shell am start ... --es host X --ei port Y).
 */
class MainActivity : Activity() {
    private lateinit var log: TextView
    private lateinit var host: EditText
    private lateinit var port: EditText

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (Build.VERSION.SDK_INT >= 33) {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), 1)
        }
        val pad = (16 * resources.displayMetrics.density).toInt()
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad * 2, pad, pad)
            setBackgroundColor(Color.WHITE)
        }
        root.addView(TextView(this).apply {
            text = "ELYON — Sprint 0"
            textSize = 20f
            setTypeface(typeface, Typeface.BOLD)
            setTextColor(Color.BLACK)
        })
        host = EditText(this).apply {
            setText(intent.getStringExtra("host") ?: "10.0.2.2")
            hint = "Adresse du PC"
        }
        port = EditText(this).apply {
            setText((intent.getIntExtra("port", 41235)).toString())
            inputType = InputType.TYPE_CLASS_NUMBER
        }
        root.addView(host)
        root.addView(port)
        fun button(label: String, action: () -> Unit) = root.addView(Button(this).apply {
            text = label
            setOnClickListener { action() }
        }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        button("Démarrer le service") { startSpike() }
        button("Arrêter le service") { stopService(Intent(this, SpikeService::class.java)) }
        button("Mesurer la latence (500 x 1 Ko)") { SpikeService.instance?.measureLatency(500, 1024) }
        button("Envoyer le presse-papiers au PC") {
            val t0 = SystemClock.elapsedRealtime()
            val clip = getSystemService(ClipboardManager::class.java).primaryClip
            val text = clip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this)?.toString()
            if (text == null) SpikeService.log("écran : presse-papiers vide") else deliver(this, text, "écran", t0)
        }
        log = TextView(this).apply {
            typeface = Typeface.MONOSPACE
            textSize = 11f
            setTextColor(Color.DKGRAY)
        }
        root.addView(ScrollView(this).apply { addView(log) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        setContentView(root)
        if (intent.getBooleanExtra("autostart", false)) startSpike()
        if (intent.getBooleanExtra("tryread", false)) SpikeService.instance?.tryReadLater(4000)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.getBooleanExtra("tryread", false)) SpikeService.instance?.tryReadLater(4000)
    }

    private fun startSpike() {
        val i = Intent(this, SpikeService::class.java)
            .putExtra(SpikeService.EXTRA_HOST, host.text.toString().trim())
            .putExtra(SpikeService.EXTRA_PORT, port.text.toString().toIntOrNull() ?: 41235)
            .putExtra(SpikeService.EXTRA_KEEPALIVE_S, intent.getLongExtra("keepalive", 30L))
        startForegroundService(i)
    }

    override fun onResume() {
        super.onResume()
        SpikeService.onJournal = { runOnUiThread { refresh() } }
        refresh()
    }

    override fun onPause() {
        SpikeService.onJournal = null
        super.onPause()
    }

    private fun refresh() {
        log.text = synchronized(SpikeService.journal) { SpikeService.journal.joinToString("\n") }
    }
}
