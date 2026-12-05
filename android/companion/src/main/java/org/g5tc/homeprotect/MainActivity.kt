package org.g5tc.homeprotect

import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.util.concurrent.Executors

class MainActivity : Activity() {
    private lateinit var vault: Vault
    private val worker = Executors.newSingleThreadExecutor()
    private val ui = Handler(Looper.getMainLooper())
    private var running = false
    private var busy = false
    private var current: Site? = null
    private var snapshot: JSONObject? = null
    private var pauseEnd = 0L
    private var lastFetch = 0L
    private lateinit var siteText: TextView
    private lateinit var stateText: TextView
    private lateinit var detail: TextView
    private lateinit var countdown: TextView
    private lateinit var enroll: Button
    private lateinit var pause: Button
    private lateinit var resume: Button
    private lateinit var remove: Button
    private lateinit var trust: Button
    private lateinit var refresh: Button
    private val ticker = object : Runnable {
        override fun run() {
            if (!running) return
            val s=snapshot?.optString("State")
            if (s=="paused") {
                val left=((pauseEnd-SystemClock.elapsedRealtime()+999)/1000).coerceAtLeast(0)
                countdown.text=if(left>0) "%02d:%02d".format(left/60,left%60) else "Schutz wird erneut geprüft…"
            }
            if (!busy && SystemClock.elapsedRealtime()-lastFetch>6000) request()
            ui.postDelayed(this,1000)
        }
    }
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        vault=Vault(this)
        val root=Ui.root(this)
        Ui.add(root,Ui.label(this,"Home Protect",30f,bold=true),0)
        siteText=Ui.label(this,"Standort wird erkannt…",15f,Ui.muted)
        Ui.add(root,siteText)
        val card=Ui.card(this)
        stateText=Ui.label(this,"Verbindung prüfen",25f,Ui.green,true)
        detail=Ui.label(this,"Nur dein Gerät. Keine Änderung für andere WLAN-Nutzer.",15f,Ui.muted)
        countdown=Ui.label(this,"",34f,Ui.green,true)
        Ui.add(card,stateText,0);Ui.add(card,detail);Ui.add(card,countdown)
        Ui.add(root,card,24)
        enroll=Ui.button(this,"Werbeblocker aktivieren"){request("enroll")}
        pause=Ui.button(this,"Werbung kurz erlauben"){choosePause()}
        resume=Ui.button(this,"Schutz wieder aktivieren"){request("resume")}
        remove=Ui.button(this,"Dieses Gerät abmelden"){
            AlertDialog.Builder(this).setTitle("Werbeblocker deaktivieren?")
                .setMessage("Dein Gerät wird dauerhaft aus der Liste entfernt. Andere Geräte bleiben unverändert.")
                .setNegativeButton("Abbrechen",null).setPositiveButton("Abmelden"){_,_->request("remove")}.show()
        }
        trust=Ui.button(this,"Router koppeln / Fingerabdruck ändern"){
            val site=current
            if(site==null){request();return@button}
            Ui.fingerprint(this,site,vault){request()}
        }
        refresh=Ui.button(this,"Status aktualisieren"){request()}
        listOf(enroll,pause,resume,remove,trust,refresh).forEach { Ui.add(root,it) }
        Ui.add(root,Ui.label(this,"DNS-Schutz über den lokalen Router. Apps mit eigenem verschlüsseltem DNS können die Filterung umgehen.",13f,Ui.muted),24)
        render()
    }
    override fun onResume(){super.onResume();running=true;request();ui.removeCallbacks(ticker);ui.post(ticker)}
    override fun onPause(){running=false;ui.removeCallbacks(ticker);super.onPause()}
    override fun onDestroy(){worker.shutdownNow();super.onDestroy()}
    private fun choosePause(){
        val seconds=intArrayOf(60,300,900,1800)
        AlertDialog.Builder(this).setTitle("Werbung erlauben")
            .setItems(arrayOf("1 Minute","5 Minuten","15 Minuten","30 Minuten")){_,i->request("pause",seconds[i])}.show()
    }
    private fun request(action: String?=null, seconds: Int=0){
        if(busy||isDestroyed)return
        val intended=current
        busy=true;lastFetch=SystemClock.elapsedRealtime();render()
        worker.execute {
            var site:Site?=null
            var data:JSONObject?=null
            var failure:String?=null
            try {
                val local=Sites.local(this);site=local.site
                if(action!=null && intended!=site) throw IllegalStateException("WLAN gewechselt. Prüfe den neuen Standort.")
                val pin=vault.fingerprint(local.site) ?: throw IllegalStateException("Router zuerst sicher koppeln.")
                val api=RouterApi(local,pin,vault.selfToken(local.site))
                data=if(action==null) api.call("/v1/self") else api.call("/v1/self/"+action,JSONObject().apply { if(action=="pause")put("Seconds",seconds) })
            } catch(e:Exception){failure=e.message?:"Router nicht erreichbar"}
            runOnUiThread {
                if(isDestroyed)return@runOnUiThread
                current=site;snapshot=data;busy=false
                pauseEnd=SystemClock.elapsedRealtime()+1000L*(data?.optInt("Remaining",0)?:0)
                render(failure)
            }
        }
    }
    private fun render(error:String?=null){
        val s=snapshot
        val state=s?.optString("State")?:"unknown"
        val enrolled=s?.optBoolean("Registered")==true
        val permitted=s?.optBoolean("Authorized")==true && s.optBoolean("Legacy")==false
        siteText.text=current?.let{"Haus "+it.id+" · "+it.gateway} ?: "Kein unterstütztes Heimnetz erkannt"
        stateText.text=when{
            error!=null->"Nicht verbunden"
            s?.optBoolean("Legacy")==true->"Bereits manuell verwaltet"
            state=="active"->"Schutz aktiv"
            state=="paused"->"Werbepause aktiv"
            state=="fallback"->"DNS im Ersatzbetrieb"
            state=="pending"->"Schutz wird aktiviert"
            state=="off"->"Werbeblocker aus"
            else->"Verbindung prüfen"
        }
        detail.text=error ?: when{
            s?.optBoolean("Legacy")==true->"Das Gerät steht schon in der alten Adblock-Liste. Entferne den alten Eintrag vor der Selbstregistrierung."
            s?.optBoolean("Authorized")==false->"Dieses Gerät ist bereits mit einem anderen App-Schlüssel gekoppelt. Administrator kann die alte Registrierung entfernen."
            state=="active"->"IPv4 und IPv6 · nur dieses Gerät."
            state=="paused"->"Der Router beendet die Pause automatisch."
            state=="fallback"->"Der originale DNS bleibt verfügbar. Die Registrierung bleibt gespeichert."
            state=="pending"->"Der Router übernimmt die Änderung beim nächsten erfolgreichen Gesundheitscheck."
            else->"Standardmäßig ungefiltert. Du entscheidest selbst."
        }
        if(state!="paused")countdown.text=""
        enroll.isEnabled=!busy&&s!=null&&permitted&&!enrolled
        pause.isEnabled=!busy&&enrolled&&permitted&&state!="paused"
        resume.isEnabled=!busy&&enrolled&&permitted&&state=="paused"
        remove.isEnabled=!busy&&enrolled&&permitted
        trust.isEnabled=!busy&&current!=null
        refresh.isEnabled=!busy
    }
}
