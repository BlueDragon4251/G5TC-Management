package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.view.WindowManager
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.text.DateFormat
import java.util.Date
import java.util.concurrent.Executors

class OpsActivity:Activity(){
    private lateinit var ui:BlueUi
    private lateinit var client:Operations
    private lateinit var status:TextView
    private lateinit var body:LinearLayout
    private val worker=Executors.newSingleThreadExecutor()
    private var house="1"
    private var page=0
    private var channel="stable"
    private var busy=false
    private val states=mutableMapOf<String,JSONObject>()
    private val errors=mutableMapOf<String,String>()
    private val channels=listOf("stable","beta","development")
    private val channelLabels=listOf("Stabil","Beta","Entwicklung")

    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        ui=BlueUi(this,dark)
        client=Operations(this)
        intent.getStringExtra("history")?.takeIf{it=="1"||it=="2"}?.let{house=it;page=2}
        val root=ui.root()
        ui.add(root,ui.button("Zurück zu Master"){finish()},0)
        ui.add(root,ui.brand("HOME MANAGER  /  BEIDE HÄUSER"),20)
        ui.add(root,ui.label("Wartung",28f,bold=true),4)
        status=ui.label("",14f,ui.muted)
        ui.add(root,status)
        body=ui.column()
        ui.add(root,body)
        refresh(false)
    }

    override fun onDestroy(){
        worker.shutdownNow()
        super.onDestroy()
    }

    private fun task(note:String,fn:()->String){
        if(busy)return
        busy=true
        body.removeAllViews()
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        status.text=note
        status.setTextColor(ui.accent)
        worker.execute{
            val result=runCatching{fn()}
            runOnUiThread{
                if(isDestroyed||isFinishing)return@runOnUiThread
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                busy=false
                status.text=result.getOrElse{it.message?:"Verbindung prüfen."}
                status.setTextColor(if(result.isSuccess)ui.muted else ui.warning)
                draw()
            }
        }
    }
    private fun read(check:Boolean){
        states.clear()
        errors.clear()
        for(h in listOf("1","2")){
            try{
                states[h]=if(check)client.request(h,"check",JSONObject().put("Channel",channel)) else client.request(h)
            }catch(e:Exception){errors[h]=e.message?:"Keine Verbindung"}
        }
    }
    private fun refresh(check:Boolean)=task(if(check)"Prüfe signierte Angebote …" else "Lade Routerstatus …"){
        read(check)
        if(errors.isEmpty())"Beide Häuser abgefragt." else "Mindestens ein Abruf fehlgeschlagen. Home Manager ab 0.7.0 erforderlich."
    }
    private fun draw(){
        body.removeAllViews()
        ui.add(body,ui.tabs(listOf("Updates","Regeln","Verlauf"),page){page=it;draw()},0)
        if(page==0){updates();return}
        ui.add(body,ui.tabs(listOf("Haus 1","Haus 2"),house.toInt()-1){house=(it+1).toString();draw()})
        val s=states[house]
        if(s==null)ui.add(body,ui.label(errors[house]?:"Nicht erreichbar",14f,ui.warning))
        else if(page==1)rules(s.getJSONObject("Rules")) else history(s)
        ui.add(body,ui.button("Status aktualisieren"){refresh(false)})
    }
    private fun updates(){
        ui.add(body,ui.label("Aktualisiert den Home Manager. Die ZTE-Firmware bleibt unverändert.",14f,ui.muted))
        ui.add(body,ui.button("Kanal · "+channelLabels[channels.indexOf(channel)]){
            AlertDialog.Builder(this).setTitle("Updatekanal").setItems(channelLabels.toTypedArray()){_,n->
                channel=channels[n];refresh(true)
            }.show()
        })
        ui.add(body,ui.button("Auf Updates prüfen",true){refresh(true)})
        val offers=mutableMapOf<String,JSONObject>()
        for(h in listOf("1","2")){
            val card=ui.card()
            ui.add(body,card,16)
            val s=states[h]
            ui.add(card,ui.label("Haus $h",19f,bold=true),0)
            if(s==null){ui.add(card,ui.label(errors[h]?:"Nicht erreichbar",14f,ui.warning));continue}
            val healthy=s.optBoolean("Healthy")
            ui.add(card,ui.label("Version "+s.getString("Version")+" · "+if(healthy)"DNS bereit" else "DNS prüfen",15f,if(healthy)ui.success else ui.warning))
            ui.add(card,ui.label(if(s.optBoolean("Synced"))"Geräteliste synchronisiert" else "Abgleich ausstehend",13f,ui.muted))
            val u=s.getJSONObject("Update")
            if(u.optString("Phase").isNotBlank())ui.add(card,ui.label(u.optString("Target")+" · "+u.optString("Detail"),14f,ui.accent))
            val f=s.optJSONObject("Offer")?:continue
            if(!s.optBoolean("Available")){ui.add(card,ui.label("Keine neuere Version in diesem Kanal.",14f,ui.success));continue}
            ui.add(card,ui.label("Verfügbar · "+f.getString("Version"),17f,ui.accent,true))
            ui.add(card,ui.label(f.optString("Notes"),14f))
            if(healthy){
                offers[h]=f
                ui.add(card,ui.button("Haus $h aktualisieren"){confirm(h,offers)})
            }
        }
        if(offers.size==2&&offers.getValue("1").getString("SHA256")==offers.getValue("2").getString("SHA256")
            &&states.values.all{it.optBoolean("Synced")}&&states.values.map{it.optString("Registry")}.distinct().size==1)
            ui.add(body,ui.button("Beide Häuser aktualisieren",true){confirm("both",offers)})
        ui.add(body,ui.button("Status aktualisieren"){refresh(false)})
    }
    private fun confirm(target:String,offers:Map<String,JSONObject>){
        val plan=Rollout.order(target).map{it to offers.getValue(it)}
        val f=plan.first().second
        val order=if(plan.size==2)"Zuerst Haus 2. Haus 1 folgt erst nach erfolgreichem Funktionstest und Geräteabgleich." else "Nur Haus $target."
        AlertDialog.Builder(this).setTitle("Home Manager "+f.getString("Version")+" installieren?")
            .setMessage(order+"\n\nDer Dienst startet kurz neu. Bitte diese Seite geöffnet lassen. Beim Verlassen läuft ein bereits gestartetes Update weiter.\n\n"+channel+" · SHA-256\n"+f.getString("SHA256"))
            .setNegativeButton("Abbrechen",null).setPositiveButton("Installieren"){_,_->
                task("Update startet …"){
                    try{client.install(plan){msg->runOnUiThread{status.text=msg}}}finally{read(false)}
                    "Installation und Prüfung abgeschlossen."
                }
            }.show()
    }

    private fun rules(r:JSONObject){
        val card=ui.card()
        ui.add(body,card)
        ui.add(card,ui.label("Automatisierungen",19f,bold=true),0)
        ui.add(card,ui.label("Gelten nur für Haus $house und laufen auch bei geschlossener App.",14f,ui.muted))
        val fields=linkedMapOf("Peer" to "30 Sekunden ohne Geräteabgleich melden","Sync" to "Wiederherstellung melden",
            "Devices" to "Neue DHCP-Geräte seit Start melden","CPU" to "Bei Hitze Prozessdaten speichern",
            "Memory" to "Bei knappem oder fallendem RAM Prozessdaten speichern",
            "DNS" to "Drei DNS-Fehler in Folge melden","RestartDNS" to "AdGuard dann neu starten (max. alle 30 Minuten)",
            "Backup" to "Unvollständiges Backup melden","RetryBackup" to "Backup einmal täglich erneut versuchen")
        val boxes=fields.mapValues{(key,title)->
            CheckBox(this).apply{
                text=title;setTextColor(ui.ink);isChecked=r.optBoolean(key)
                ui.add(card,this,6)
            }
        }
        fun limit(key:String,label:String):EditText{
            ui.add(card,ui.label(label,13f,ui.muted))
            return EditText(this).apply{
                inputType=android.text.InputType.TYPE_CLASS_NUMBER
                setText(r.getInt(key).toString());setTextColor(ui.ink)
                ui.add(card,this,0)
            }
        }
        val cpu=limit("MaxC","CPU-Grenze in °C · 60–100")
        val ram=limit("MinMB","Freier RAM in MiB · 64–512")
        ui.add(card,ui.button("Regeln für Haus $house speichern",true){
            val c=cpu.text.toString().toIntOrNull()?:0
            val m=ram.text.toString().toIntOrNull()?:0
            val data=JSONObject().put("MaxC",c).put("MinMB",m)
            boxes.forEach{(key,b)->data.put(key,b.isChecked)}
            val err=when{
                c !in 60..100||m !in 64..512 -> "Bitte die angegebenen Grenzwerte einhalten."
                data.getBoolean("RestartDNS")&&!data.getBoolean("DNS") -> "Für den Neustart auch DNS-Fehler aktivieren."
                data.getBoolean("RetryBackup")&&!data.getBoolean("Backup") -> "Für Wiederholungen auch die Backup-Prüfung aktivieren."
                else -> null
            }
            if(err!=null)Toast.makeText(this,err,Toast.LENGTH_LONG).show()
            else task("Speichere …"){
                states[house]=client.request(house,"rules",JSONObject().put("Rules",data))
                "Regeln für Haus $house gespeichert."
            }
        })
    }

    private fun history(s:JSONObject){
        ui.add(body,ui.button(if(EventJob.enabled(this))"Handy-Meldungen ausschalten" else "Handy-Meldungen einschalten"){
            if(EventJob.enabled(this)){EventJob.schedule(this,false);draw()}
            else if(android.os.Build.VERSION.SDK_INT>=33&&checkSelfPermission("android.permission.POST_NOTIFICATIONS")!=0)
                requestPermissions(arrayOf("android.permission.POST_NOTIFICATIONS"),81)
            else alerts()
        })
        ui.add(body,ui.label("Für beide Häuser. Android ruft Meldungen regelmäßig über WLAN oder Tailscale ab. Verzögerungen sind möglich.",13f,ui.muted))
        val rows=s.optJSONArray("Events")
        if(rows==null||rows.length()==0){ui.add(body,ui.label("Noch keine Ereignisse für Haus $house.",15f));return}
        for(i in rows.length()-1 downTo 0){
            val event=rows.getJSONObject(i)
            val card=ui.card()
            ui.add(card,ui.label(DateFormat.getDateTimeInstance().format(Date(1000L*event.getLong("At"))),13f,ui.accent,true),0)
            ui.add(card,ui.label(event.getString("Message"),15f))
            ui.add(body,card)
        }
    }
    private fun alerts(){
        val ok=EventJob.schedule(this,true)
        status.text=if(ok)"Handy-Meldungen aktiviert." else "Benachrichtigungen in Android prüfen."
        draw()
    }
    override fun onRequestPermissionsResult(code:Int,permissions:Array<out String>,results:IntArray){
        super.onRequestPermissionsResult(code,permissions,results)
        if(code==81&&results.firstOrNull()==0)alerts()
    }
}
