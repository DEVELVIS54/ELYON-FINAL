package com.elyon.entry

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.ImageDecoder
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.LuminanceSource
import com.google.zxing.MultiFormatReader
import com.google.zxing.NotFoundException
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Scan du QR code d'appairage : CameraX (AndroidX) et ZXing (Java pur), sans
 * Google Play Services. L'image de la camera n'est ni enregistree ni
 * transmise ; seul le texte du QR code est rendu a l'application, qui le
 * verifie strictement (PairingUri).
 */
class ScanActivity : ComponentActivity() {
    companion object {
        const val EXTRA_URI = "uri"
    }

    private val analysis = Executors.newSingleThreadExecutor()
    private val done = AtomicBoolean(false)
    private lateinit var preview: PreviewView
    private lateinit var hint: TextView

    private val reader = MultiFormatReader().apply {
        setHints(mapOf(DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE)))
    }

    private val askCamera = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) startCamera() else hint.text = "Autorisez la caméra, ou importez une image du QR code."
    }

    private val pickImage = registerForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) decodeImage(uri)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = resources.displayMetrics.density
        fun dp(v: Int) = (v * d).toInt()
        val root = FrameLayout(this).apply { setBackgroundColor(Color.BLACK) }
        preview = PreviewView(this).apply { scaleType = PreviewView.ScaleType.FILL_CENTER }
        root.addView(preview, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))

        // Cadre de visee.
        val frame = View(this).apply {
            background = GradientDrawable().apply {
                setColor(Color.TRANSPARENT)
                setStroke(dp(3), Color.WHITE)
                cornerRadius = dp(18).toFloat()
            }
        }
        root.addView(frame, FrameLayout.LayoutParams(dp(250), dp(250), Gravity.CENTER))

        val top = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(24), dp(56), dp(24), dp(16))
            setBackgroundColor(0xCC000000.toInt())
        }
        top.addView(TextView(this).apply {
            text = "Appairer avec le PC"
            setTextColor(Color.WHITE)
            textSize = 20f
            typeface = Typeface.DEFAULT_BOLD
        })
        hint = TextView(this).apply {
            text = "Visez le QR code affiché par Elyon sur le PC (valable 60 s)."
            setTextColor(0xFFD4D4D8.toInt())
            textSize = 14f
            setPadding(0, dp(6), 0, 0)
        }
        top.addView(hint)
        root.addView(top, FrameLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT, Gravity.TOP))

        val bottom = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER
            setPadding(dp(16), dp(16), dp(16), dp(40))
            setBackgroundColor(0xCC000000.toInt())
        }
        fun button(label: String, filled: Boolean, action: () -> Unit) = Button(this).apply {
            text = label
            isAllCaps = false
            setTextColor(if (filled) Color.BLACK else Color.WHITE)
            background = GradientDrawable().apply {
                setColor(if (filled) Color.WHITE else Color.TRANSPARENT)
                setStroke(dp(1), Color.WHITE)
                cornerRadius = dp(10).toFloat()
            }
            setOnClickListener { action() }
        }
        bottom.addView(button("Importer une image", false) {
            pickImage.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
        }, LinearLayout.LayoutParams(0, dp(48), 1f).apply { marginEnd = dp(12) })
        bottom.addView(button("Annuler", true) { finish() }, LinearLayout.LayoutParams(0, dp(48), 1f))
        root.addView(bottom, FrameLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT, Gravity.BOTTOM))
        setContentView(root)

        if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) startCamera()
        else askCamera.launch(Manifest.permission.CAMERA)
    }

    private fun startCamera() {
        val future = ProcessCameraProvider.getInstance(this)
        future.addListener({
            val provider = future.get()
            val p = Preview.Builder().build().also { it.surfaceProvider = preview.surfaceProvider }
            val a = ImageAnalysis.Builder()
                .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                .build()
            a.setAnalyzer(analysis) { image -> analyze(image) }
            try {
                provider.unbindAll()
                provider.bindToLifecycle(this, CameraSelector.DEFAULT_BACK_CAMERA, p, a)
            } catch (e: Exception) {
                hint.text = "Caméra indisponible : importez une image du QR code."
            }
        }, mainExecutor)
    }

    private fun analyze(image: ImageProxy) {
        try {
            if (done.get()) return
            val plane = image.planes[0] // luminance (Y) du format YUV_420_888
            val buf = plane.buffer
            val data = ByteArray(buf.remaining()).also { buf.get(it) }
            val source = PlanarYUVLuminanceSource(data, plane.rowStride, image.height, 0, 0, image.width, image.height, false)
            decode(source)?.let { deliver(it) }
        } finally {
            image.close()
        }
    }

    private fun decode(source: LuminanceSource): String? = try {
        reader.decodeWithState(BinaryBitmap(HybridBinarizer(source))).text
    } catch (e: NotFoundException) {
        null
    } catch (e: Exception) {
        null
    } finally {
        reader.reset()
    }

    private fun decodeImage(uri: Uri) {
        analysis.execute {
            val text = try {
                val bmp = if (Build.VERSION.SDK_INT >= 28) {
                    ImageDecoder.decodeBitmap(ImageDecoder.createSource(contentResolver, uri)) { dec, _, _ ->
                        dec.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    }
                } else null
                bmp?.let { decodeBitmap(it) }
            } catch (e: Exception) {
                null
            }
            runOnUiThread {
                if (text != null) deliver(text) else hint.text = "Aucun QR code trouvé dans cette image."
            }
        }
    }

    private fun decodeBitmap(bmp: Bitmap): String? {
        val w = bmp.width
        val h = bmp.height
        val px = IntArray(w * h)
        bmp.getPixels(px, 0, w, 0, 0, w, h)
        return decode(RGBLuminanceSource(w, h, px))
    }

    private fun deliver(text: String) {
        if (!done.compareAndSet(false, true)) return
        runOnUiThread {
            setResult(RESULT_OK, Intent().putExtra(EXTRA_URI, text))
            finish()
        }
    }

    override fun onDestroy() {
        analysis.shutdown()
        super.onDestroy()
    }
}
