package org.g5tc.homeprotect

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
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
    private lateinit var appearance: BlueUi
    private var lastError: String? = null
    private var peerWarning=false
    private lateinit var roamingText:TextView
    private val worker = Executors.newSingleThreadExecutor()
    private val ui = Handler(Looper.getMainLooper())
    private var running = false
    private var busy = false
    private var refreshing = false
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
    private lateinit var scanQr: Button
    private var pairingSite: String? = null
    private val ticker = object : Runnable {
        override fun run() {
            if (!running) return
            val s=snapshot?.optString("State")
            if (s=="paused") {
                val left=((pauseEnd-SystemClock.elapsedRealtime()+999)/1000).coerceAtLeast(0)
                countdown.text=if(left>0) "%02d:%02d".format(left/60,left%60) else "Schutz wird erneut geprüft…"
            }
            if (!busy && !refreshing && SystemClock.elapsedRealtime()-lastFetch>6000) request()
            ui.postDelayed(this,1000)
        }
    }
    override fun onCreate(savedInstanceState: Bundle?) {
        val dark = Appearance.isDark(this)
        setTheme(if (dark) R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        vault=Vault(this)
        pairingSite=savedInstanceState?.getString("pairingSite")
        appearance=BlueUi(this,dark)
        val root=appearance.root()
        val header=LinearLayout(this).apply { orientation=LinearLayout.HORIZONTAL; gravity=android.view.Gravity.CENTER_VERTICAL }
        val heading=appearance.column()
        heading.addView(appearance.brand("BLUEIT / HOME NETWORK"))
        appearance.add(heading,appearance.label("Home Protect",28f,bold=true),5)
        siteText=appearance.label("Standort wird erkannt…",14f,appearance.muted)
        heading.addView(siteText)
        header.addView(heading,LinearLayout.LayoutParams(0,-2,1f))
        val theme=appearance.button("Design",false){chooseAppearance()}
        theme.contentDescription="Darstellung ändern"
        header.addView(theme,LinearLayout.LayoutParams(-2,-2))
        appearance.add(root,header,0)

        val card=appearance.card(highlight=true)
        val shield=ImageView(this).apply {
            setImageResource(R.drawable.ic_shield)
            contentDescription=null
            importantForAccessibility=android.view.View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        card.addView(shield,LinearLayout.LayoutParams(appearance.dp(54),appearance.dp(54)))
        stateText=appearance.label("Verbindung prüfen",25f,appearance.accent,true)
        detail=appearance.label("Nur dein Gerät. Keine Änderung für andere WLAN-Nutzer.",15f,appearance.muted)
        countdown=appearance.label("",36f,appearance.accent,true)
        appearance.add(card,stateText,12);appearance.add(card,detail,8);appearance.add(card,countdown,8)
        roamingText=appearance.label("",13f,appearance.muted)
        appearance.add(card,roamingText,12)
        appearance.add(root,card,24)
        enroll=appearance.button("Werbeblocker aktivieren",true){request("enroll")}
        pause=appearance.button("Werbung kurz erlauben",true){choosePause()}
        resume=appearance.button("Schutz wieder aktivieren",true){request("resume")}
        remove=appearance.button("Dieses Gerät abmelden",false,danger=true){
            AlertDialog.Builder(this).setTitle("Werbeblocker deaktivieren?")
                .setMessage("Dein Gerät wird dauerhaft abgemeldet. Bei verbundenen Häusern gilt dies für beide Standorte. Andere Geräte bleiben unverändert.")
                .setNegativeButton("Abbrechen",null).setPositiveButton("Abmelden"){_,_->request("remove")}.show()
        }
        listOf(enroll,pause,resume,remove).forEach { appearance.add(root,it,12) }
        appearance.add(root,appearance.brand("ROUTER & VERBINDUNG"),28)
        trust=appearance.button("Router koppeln / Fingerabdruck ändern",false){
            val site=current
            if(site==null){request();return@button}
            Ui.fingerprint(this,site,vault){request()}
        }
        refresh=appearance.button("Status aktualisieren",false){request()}
        scanQr=appearance.button("Router per QR-Code koppeln",false){
            val target=current
            if(target==null){request();return@button}
            pairingSite=target.id
            if(!PairingUi.scan(this)) pairingSite=null
        }
        listOf(scanQr,trust,refresh).forEach { appearance.add(root,it,8) }
        appearance.add(root,appearance.label("DNS-Schutz über den lokalen Router. Apps mit eigenem verschlüsseltem DNS können die Filterung umgehen.",13f,appearance.muted),24)
        appearance.add(root,appearance.label("BlueIT · Home Protect 0.5.2",12f,appearance.muted),12)
        render()
    }
    private fun chooseAppearance(){
        val modes=Appearance.modes
        AlertDialog.Builder(this).setTitle("Darstellung")
            .setSingleChoiceItems(arrayOf("Systemeinstellung","Hell","Dunkel"),modes.indexOf(Appearance.mode(this))){dialog,i->
                dialog.dismiss()
                if(Appearance.mode(this)!=modes[i]){
                    Appearance.save(this,modes[i])
                    recreate()
                }
            }.setNegativeButton("Schließen",null).show()
    }
    override fun onSaveInstanceState(outState: Bundle){
        outState.putString("pairingSite",pairingSite)
        super.onSaveInstanceState(outState)
    }
    @Deprecated("Native Activity scanner callback")
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?){
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode!=PairingUi.REQUEST_CODE)return
        val target=Sites.all.firstOrNull{it.id==pairingSite}
        pairingSite=null
        val raw=PairingUi.result(requestCode,resultCode,data)?:return
        if(target!=null)PairingUi.accept(this,target,vault,raw){lastFetch=0;request()}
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
        if(isDestroyed||busy||(action==null&&refreshing))return
        val intended=current
        if(action==null)refreshing=true else{busy=true;render()}
        lastFetch=SystemClock.elapsedRealtime()
        worker.execute {
            var site:Site?=null
            var data:JSONObject?=null
            var failure:String?=null
            var warning=false
            try {
                val local=Sites.local(this);site=local.site
                if(action!=null && intended!=site) throw IllegalStateException("WLAN gewechselt. Prüfe den neuen Standort.")
                val pin=vault.fingerprint(local.site) ?: throw IllegalStateException("Router zuerst sicher koppeln.")
                val api=RouterApi(local,pin,vault.selfToken(local.site))
                data=if(action==null) api.call("/v1/self") else api.call("/v1/self/"+action,JSONObject().apply { if(action=="pause")put("Seconds",seconds) })
                warning=!vault.learnPeer(local.site,data)
            } catch(e:Exception){failure=e.message?:"Router nicht erreichbar"}
            runOnUiThread {
                if(isDestroyed)return@runOnUiThread
                current=site;snapshot=data
                if(action==null)refreshing=false else busy=false
                pauseEnd=SystemClock.elapsedRealtime()+1000L*(data?.optInt("Remaining",0)?:0)
                lastError=failure
                peerWarning=warning
                render()
            }
        }
    }
    private fun setText(view:TextView,value:String){if(view.text.toString()!=value)view.text=value}
    private fun render(){
        val error=lastError
        val s=snapshot
        val state=s?.optString("State")?:"unknown"
        val enrolled=s?.optBoolean("Registered")==true
        val permitted=s?.optBoolean("Authorized")==true && s.optBoolean("Legacy")==false && state!="sync_pending"
        setText(siteText,current?.let{"Haus "+it.id+" · "+it.gateway} ?: "Kein unterstütztes Heimnetz erkannt")
        setText(stateText,when{
            error!=null->"Nicht verbunden"
            s?.optBoolean("Legacy")==true->"Bereits manuell verwaltet"
            state=="sync_pending"->"Standortabgleich ausstehend"
            s?.optBoolean("Authorized")==false->"Kopplung erneuern"
            state=="active"->"Schutz aktiv"
            state=="paused"->"Werbepause aktiv"
            state=="fallback"->"DNS im Ersatzbetrieb"
            state=="pending"->"Schutz wird aktiviert"
            state=="off"->"Werbeblocker aus"
            else->"Verbindung prüfen"
        })
        setText(detail,error ?: when{
            s?.optBoolean("Legacy")==true->"Das Gerät steht schon in der alten Adblock-Liste. Entferne den alten Eintrag vor der Selbstregistrierung."
            state=="sync_pending"->"Die gemeinsame Registrierung konnte noch nicht überprüft werden. Verbinde dich erneut, sobald beide Router erreichbar sind."
            s?.optBoolean("Authorized")==false->"Dieses Gerät ist bereits mit einem anderen App-Schlüssel gekoppelt. Administrator kann die alte Registrierung entfernen."
            state=="active"->"IPv4 und IPv6 · nur dieses Gerät."
            state=="paused"->"Der Router beendet die Pause automatisch."
            state=="fallback"->"Der originale DNS bleibt verfügbar. Die Registrierung bleibt gespeichert."
            state=="pending"->"Der Router übernimmt die Änderung beim nächsten erfolgreichen Gesundheitscheck."
            else->"Standardmäßig ungefiltert. Du entscheidest selbst."
        })
        setText(roamingText,when {
            peerWarning->"Partner-Zertifikat weicht ab. Keine automatische Vertrauensänderung."
            s?.optString("Sync")=="connected"->"Gemeinsamer Schutz · beide Häuser verbunden"
            s?.optString("Sync")=="offline"->"Partnerabgleich offline · lokaler Schutz bleibt möglich"
            else->"Lokaler Schutz · zweiter Router noch nicht verbunden"
        })
        stateText.setTextColor(when {
            error!=null || s?.optBoolean("Authorized")==false || state=="fallback" || state=="paused" -> appearance.warning
            state=="active" -> appearance.success
            else -> appearance.ink
        })
        countdown.visibility=if(state=="paused") android.view.View.VISIBLE else android.view.View.GONE
        if(state!="paused")countdown.text=""
        enroll.visibility=if(!enrolled) android.view.View.VISIBLE else android.view.View.GONE
        pause.visibility=if(enrolled&&state!="paused") android.view.View.VISIBLE else android.view.View.GONE
        resume.visibility=if(enrolled&&state=="paused") android.view.View.VISIBLE else android.view.View.GONE
        remove.visibility=if(enrolled) android.view.View.VISIBLE else android.view.View.GONE
        enroll.isEnabled=!busy&&s!=null&&permitted&&!enrolled
        pause.isEnabled=!busy&&enrolled&&permitted&&state!="paused"
        resume.isEnabled=!busy&&enrolled&&permitted&&state=="paused"
        remove.isEnabled=!busy&&enrolled&&permitted
        scanQr.isEnabled=!busy&&current!=null
        trust.isEnabled=!busy&&current!=null
        refresh.isEnabled=!busy
    }
}
