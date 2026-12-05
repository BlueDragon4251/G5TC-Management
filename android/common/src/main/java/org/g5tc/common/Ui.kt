package org.g5tc.common

import android.app.Activity
import android.app.AlertDialog
import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.view.Gravity
import android.view.View
import android.widget.*

object Ui {
    val green = Color.rgb(21,94,84)
    val ink = Color.rgb(24,36,35)
    val muted = Color.rgb(84,101,98)
    val surface = Color.rgb(237,245,242)
    fun dp(context: Context, n: Int): Int = (n * context.resources.displayMetrics.density + .5f).toInt()
    fun label(c: Context, s: String, size: Float, color: Int = ink, bold: Boolean = false): TextView =
        TextView(c).apply { text=s; textSize=size; setTextColor(color); if (bold) setTypeface(typeface, Typeface.BOLD) }
    fun column(c: Context, padding: Int = 0): LinearLayout = LinearLayout(c).apply {
        orientation=LinearLayout.VERTICAL; setPadding(dp(c,padding),dp(c,padding),dp(c,padding),dp(c,padding))
    }
    fun card(c: Context): LinearLayout = column(c,18).apply {
        background=GradientDrawable().apply { setColor(surface); cornerRadius=dp(c,20).toFloat() }
    }
    fun add(parent: LinearLayout, view: View, top: Int = 10) {
        parent.addView(view, LinearLayout.LayoutParams(-1,-2).apply { topMargin=dp(parent.context,top) })
    }
    fun button(c: Context, s: String, click: () -> Unit): Button = Button(c).apply {
        text=s; isAllCaps=false; textSize=16f; minHeight=dp(c,48); setOnClickListener { click() }
    }
    fun root(a: Activity): LinearLayout {
        val outer=ScrollView(a).apply { isFillViewport=true; setBackgroundColor(Color.WHITE) }
        val inner=column(a,20).apply { setPadding(dp(a,20),dp(a,48),dp(a,20),dp(a,36)) }
        outer.addView(inner); a.setContentView(outer)
        return inner
    }
    fun fingerprint(a: Activity, site: Site, vault: Vault, onSaved: () -> Unit) {
        val input=EditText(a).apply { hint="64 Hex-Zeichen"; setSingleLine(false); inputType=android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS or android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE; setText(vault.fingerprint(site).orEmpty()) }
        val dialog=AlertDialog.Builder(a).setTitle("Router in Haus " + site.id + " koppeln")
            .setMessage("Verwende den SHA-256-Fingerabdruck aus dem vertrauenswürdigen Router-Terminal. Dies ist kein Router-Passwort. Nicht blind einen fremden Fingerabdruck übernehmen.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                try { vault.setFingerprint(site,input.text.toString()); dialog.dismiss(); onSaved() }
                catch(e: Exception){ input.error=e.message ?: "Ungültiger Fingerabdruck" }
            }
        }
        dialog.show()
    }
}
