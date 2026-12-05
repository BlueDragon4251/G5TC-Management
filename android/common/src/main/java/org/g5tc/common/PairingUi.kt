package org.g5tc.common

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Color
import android.widget.ImageView
import android.widget.TextView
import android.widget.Toast
import com.google.zxing.BarcodeFormat
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.integration.android.IntentIntegrator

/** Offline scanning. Existing HTTPS certificate and IP-SAN verification remain mandatory. */
@Suppress("DEPRECATION")
object PairingUi {
    fun scan(activity: Activity) {
        IntentIntegrator(activity)
            .setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
            .setPrompt("G5TC-Kopplungscode scannen")
            .setBeepEnabled(false)
            .setBarcodeImageEnabled(false)
            .setOrientationLocked(false)
            .initiateScan()
    }
    fun result(requestCode: Int, resultCode: Int, data: Intent?): String? =
        IntentIntegrator.parseActivityResult(requestCode,resultCode,data)?.contents

    fun accept(activity: Activity, expected: Site, vault: Vault, raw: String, onSaved: () -> Unit) {
        try {
            val p=PairingPayload.parse(raw)
            require(p.house==expected.id) { "Der QR-Code gehört zu Haus "+p.house+", nicht zu Haus "+expected.id+"." }
            val old=vault.fingerprint(expected)
            if(old==p.fingerprint){onSaved();return}
            val title=if(old==null)"Router koppeln" else "Router-Zertifikat ersetzen?"
            val intro=if(old==null)"Nur bestätigen, wenn der Code aus deinem vertrauenswürdigen Router-Terminal oder der bereits gekoppelten Master-App stammt." else "Der Code enthält einen anderen Fingerabdruck als bisher. Nur bei einem absichtlichen Zertifikatswechsel bestätigen."
            AlertDialog.Builder(activity).setTitle(title)
                .setMessage(intro+"\n\nHaus "+expected.id+" · "+expected.gateway+"\nSHA-256:\n"+p.fingerprint)
                .setNegativeButton("Abbrechen",null)
                .setPositiveButton("Vertrauen"){_,_->
                    try { vault.setFingerprint(expected,p.fingerprint); onSaved() }
                    catch(e:Exception){Toast.makeText(activity,e.message,Toast.LENGTH_LONG).show()}
                }.show()
        }catch(e:Exception){Toast.makeText(activity,e.message,Toast.LENGTH_LONG).show()}
    }

    /** Only the public pin is shown. Never include a bearer token. */
    fun show(activity: Activity, site: Site, fingerprint: String) {
        try {
            val payload=PairingPayload.encode(site.id,fingerprint)
            val size=768
            val matrix=QRCodeWriter().encode(payload,BarcodeFormat.QR_CODE,size,size)
            val pixels=IntArray(size*size){i->if(matrix[i%size,i/size])Color.BLACK else Color.WHITE}
            val bitmap=Bitmap.createBitmap(pixels,size,size,Bitmap.Config.ARGB_8888)
            val body=Ui.column(activity,16)
            val image=ImageView(activity).apply{
                setImageBitmap(bitmap); adjustViewBounds=true
                setBackgroundColor(Color.WHITE)
                contentDescription="Kopplungscode für Haus "+site.id
                scaleType=ImageView.ScaleType.FIT_CENTER
            }
            body.addView(image,android.widget.LinearLayout.LayoutParams(-1,Ui.dp(activity,260)))
            val note=TextView(activity).apply{
                text="Haus "+site.id+" · "+site.gateway+"\nMit Home Protect oder G5TC Master scannen. Enthält nur den öffentlichen Zertifikatsfingerabdruck, keine Zugangsdaten."
            }
            Ui.add(body,note,12)
            AlertDialog.Builder(activity).setTitle("Router-Kopplungscode").setView(body)
                .setPositiveButton("Schließen",null).show()
        }catch(e:Exception){Toast.makeText(activity,e.message,Toast.LENGTH_LONG).show()}
    }
}
