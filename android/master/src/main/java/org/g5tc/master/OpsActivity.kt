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
        intent.getStringExtra("rules")?.takeIf{it=="1"||it=="2"}?.let{house=it;page=1}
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
                states[h]=client.status(h,if(check)channel else null)
            }catch(e:Exception){errors[h]=e.message?:"Keine Verbindung"}
        }
    }
    private fun refresh(check:Boolean)=task(if(check)"Prüfe signierte Angebote …" else "Lade Routerstatus …"){
        read(check)
        if(errors.isEmpty())"Beide Häuser abgefragt." else "Mindestens ein Abruf fehlgeschlagen. Home Manager ab 0.7.0 erforderlich."
    }
    private fun draw(){
        body.removeAllViews()
        val tabs=ui.tabs(listOf("Updates","Regeln","Verlauf","Backups"),page){page=it;draw()}
        for(i in 0 until tabs.childCount){
            (tabs.getChildAt(i) as? Button)?.apply{minWidth=0;minimumWidth=0;textSize=12f;setPadding(0,ui.dp(10),0,ui.dp(10))}
        }
        ui.add(body,tabs,0)
        if(page==0){updates();return}
        ui.add(body,ui.tabs(listOf("Haus 1","Haus 2"),house.toInt()-1){house=(it+1).toString();draw()})
        val s=states[house]
        if(s==null)ui.add(body,ui.label(errors[house]?:"Nicht erreichbar",14f,ui.warning))
        else when(page){1->rules(s.getJSONObject("Rules"));2->history(s);else->backups(s)}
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
            clock(card,s,true)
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
            "Backup" to "Unvollständiges Backup melden","RetryBackup" to BackupReports.retryLabel(states[house]?.optString("Version").orEmpty()))
        val boxes=fields.mapValues{(key,title)->
            CheckBox(this).apply{
                text=title;setTextColor(ui.ink);isChecked=r.optBoolean(key)
                ui.add(card,this,6)
            }
        }
        if(BackupReports.supported(states[house]?.optString("Version").orEmpty())){
            ui.add(card,ui.label("Bei Änderungen an Quelldateien wartet der Router vor dem nächsten Versuch mindestens 5, dann 15 und dann 30 Minuten. Sperren und Speicherreserve gelten weiter.",13f,ui.muted))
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
                client.request(house,"rules",JSONObject().put("Rules",data))
                states[house]=client.status(house)
                "Regeln für Haus $house gespeichert."
            }
        })
    }

    private fun clock(parent:LinearLayout,s:JSONObject,controls:Boolean=false){
        val info=s.optJSONObject("Info")?:return
        if(!info.has("Offset")){
            ui.add(parent,ui.label("Handy-Zeitvergleich ungenau · erneut aktualisieren",13f,ui.warning))
        }else{
            val drift=info.getLong("Offset")
            val color=if(RouterClock.warning(drift))ui.warning else ui.muted
            ui.add(parent,ui.label(RouterClock.label(drift),14f,color,true))
            if(RouterClock.warning(drift))ui.add(parent,ui.label("Referenz: Handyuhr. Diese Messung setzt keine Uhr.",13f,ui.muted),4)
        }
        val server=info.optJSONObject("Clock")?:return
        val enabled=server.optBoolean("Enabled")
        val state=server.optString("State")
        val color=when(state){"ok","corrected"->ui.success;"disabled","waiting"->ui.muted;else->ui.warning}
        ui.add(parent,ui.label("UTC-Automatik · "+server.optString("Detail"),14f,color,true))
        if(server.optBoolean("Measured")){
            ui.add(parent,ui.label("Letzter unabhängiger Vergleich: "+RouterClock.label(server.optLong("OffsetMs")),13f,ui.muted))
        }
        if(!controls)return
        val target=s.getString("House")
        ui.add(parent,ui.button(if(enabled)"UTC-Automatik ausschalten" else "UTC-Automatik einschalten"){
            AlertDialog.Builder(this).setTitle("Haus $target · UTC-Automatik")
                .setMessage(if(enabled)"Stoppt weitere automatische Zeitkorrekturen. Die aktuelle Uhrzeit bleibt erhalten."
                    else "Prüft regelmäßig NTP und unabhängige HTTPS-Zeitquellen. Bei Übereinstimmung darf die Systemzeit korrigiert werden (auch rückwärts). Backups, OTA und Schutzpausen haben Vorrang. ZTE-Zeitdienste bleiben unverändert.")
                .setNegativeButton("Abbrechen",null).setPositiveButton(if(enabled)"Ausschalten" else "Einschalten"){_,_->
                    task("Speichere Zeitregel …"){
                        client.request(target,if(enabled)"clock-disable" else "clock-enable")
                        states[target]=client.status(target)
                        if(enabled)"UTC-Automatik ausgeschaltet." else "UTC-Automatik aktiviert. Prüfung erfolgt im Hintergrund."
                    }
                }.show()
        })
    }

    private fun backups(s:JSONObject){
        val b=s.optJSONObject("Info")?.optJSONObject("Backup")
        if(b==null){
            ui.add(body,ui.label("Backup-Details benötigen Home Manager 0.7.1 auf beiden Häusern und eine Verbindung zum Zielrouter.",14f,ui.warning))
            return
        }
        val card=ui.card(true)
        ui.add(body,card)
        val state=b.optString("State")
        val free=b.optInt("FreeMB")
        val need=b.optInt("NeededMB")
        val last=b.optString("Last")
        val day=if(last.length==8)last.substring(6)+"."+last.substring(4,6)+"."+last.take(4) else "unbekannt"
        val ink=when(state){"ok"->ui.success;"running"->ui.accent;else->ui.warning}
        ui.add(card,ui.brand("VERSCHLÜSSELTE SICHERUNGEN"),0)
        ui.add(card,ui.label(b.getString("Detail"),18f,ink,true))
        ui.add(card,ui.label("Letztes Tagesarchiv · "+day,14f))
        ui.add(card,ui.label(b.optInt("Days").toString()+" Tageskopien · "+b.optInt("Weeks")+" Wochenkopien",14f,ui.muted))
        ui.add(card,ui.label("$free MiB frei · $need MiB für den Start erforderlich",14f,if(free<need)ui.warning else ui.muted))
        if(free<need)ui.add(card,ui.label("Alte Sicherungen auslagern oder die Aufbewahrung prüfen.",13f,ui.warning))
        if(state!="running"){
            ui.add(card,ui.button("Tagesbackup starten",true){
                AlertDialog.Builder(this).setTitle("Haus $house sichern?")
                    .setMessage("Startet das vorhandene Backup-Skript. Ein heutiges Archiv bleibt erhalten. Die eingerichtete Rotation gilt auch hier.")
                    .setNegativeButton("Abbrechen",null).setPositiveButton("Starten"){_,_->
                        task("Backup wird angefordert …"){
                            client.request(house,"backup-now")
                            states[house]=client.status(house)
                            "Backup angefordert. Nach etwa einer Minute den Status aktualisieren."
                        }
                    }.show()
            })
        }
        if(BackupReports.supported(s.optString("Version"))){
            val target=house
            ui.add(card,ui.button("Backup-Protokoll anzeigen"){
                task("Lade Backup-Protokoll …"){
                    val reports=client.request(target,"backup-history").optJSONArray("Reports")
                    val text=if(reports==null||reports.length()==0)"Noch kein Ergebnis gespeichert."
                    else (reports.length()-1 downTo 0).joinToString("\n\n"){i->
                        val row=reports.getJSONObject(i)
                        BackupReports.line(row.optString("At"),row.optString("State"),row.optString("Detail"))
                    }
                    runOnUiThread {
                        if(!isFinishing&&!isDestroyed)AlertDialog.Builder(this)
                            .setTitle("Haus $target · Backup-Protokoll")
                            .setMessage(text).setPositiveButton("Schließen",null).show()
                    }
                    "Bis zu 16 Ergebnisse aus Haus $target · lokale Anzeige der Routerzeit"
                }
            })
        }
        val p=b.getJSONObject("Policy")
        val policy=ui.card()
        ui.add(body,policy,16)
        ui.add(policy,ui.label("Aufbewahrung",19f,bold=true),0)
        val enabled=CheckBox(this).apply{
            text="Zusätzliche Rotation in Haus $house"
            setTextColor(ui.ink)
            isChecked=p.getBoolean("Enabled")
        }
        ui.add(policy,enabled)
        ui.add(policy,ui.label("Die gewählten Obergrenzen gelten auch bei ausreichend Speicher. Die Platzregel darf bei Bedarf weitere ältere Kopien entfernen. Baseline und Kopplung bleiben erhalten. Die Router-Rotation läuft weiter.",13f,ui.muted))
        val flexible=CheckBox(this).apply{
            text="Bei Platzmangel bis auf 3 Tages- und 1 Wochenkopie reduzieren"
            setTextColor(ui.ink)
            isChecked=p.optBoolean("Flexible")
            isEnabled=enabled.isChecked
        }
        enabled.setOnCheckedChangeListener{_,on->flexible.isEnabled=on}
        ui.add(policy,flexible)
        fun field(title:String,key:String):EditText{
            ui.add(policy,ui.label(title,14f,ui.muted))
            val input=EditText(this)
            input.inputType=android.text.InputType.TYPE_CLASS_NUMBER
            input.setTextColor(ui.ink)
            input.setText(p.getInt(key).toString())
            ui.add(policy,input,0)
            return input
        }
        val daily=field("Tageskopien · 3 bis 7","Daily")
        val weekly=field("Wochenkopien · 1 bis 4","Weekly")
        ui.add(policy,ui.button("Aufbewahrung speichern"){
            val d=daily.text.toString().toIntOrNull()?:0
            val w=weekly.text.toString().toIntOrNull()?:0
            if(d !in 3..7||w !in 1..4){
                Toast.makeText(this,"Bitte die Grenzwerte einhalten.",Toast.LENGTH_LONG).show()
            }else{
                val on=enabled.isChecked
                val count=(b.getInt("Days")-d).coerceAtLeast(0)+(b.getInt("Weeks")-w).coerceAtLeast(0)
                val extra=on&&flexible.isChecked
                val values=JSONObject().put("Enabled",on).put("Daily",d).put("Weekly",w).put("Flexible",extra)
                val msg=if(on)"Die neuesten $d Tages- und $w Wochenkopien behalten. Nach heutigem Stand fallen $count ältere Archive weg. Die Bereinigung kann in der nächsten Minute starten und lässt sich nicht rückgängig machen." +
                    (if(extra)" Bei Platzmangel dürfen weitere Archive bis auf 3 Tageskopien und 1 Wochenkopie entfernt werden." else "")
                    else "Nur die zusätzliche Rotation ausschalten. Der bisherige Sicherungsplan bleibt aktiv."
                AlertDialog.Builder(this).setTitle("Aufbewahrung für Haus $house").setMessage(msg)
                    .setNegativeButton("Abbrechen",null).setPositiveButton(if(on)"Regel aktivieren" else "Ausschalten"){_,_->
                        task("Speichere …"){
                            client.request(house,"backup-policy",JSONObject().put("Policy",values))
                            states[house]=client.status(house)
                            "Aufbewahrung in Haus $house gespeichert."
                        }
                    }.show()
            }
        })
    }

    private fun history(s:JSONObject){
        clock(body,s)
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
            val raw=1000L*event.getLong("At")
            val shown=event.optLong("DisplayMs",raw)
            val formatter=DateFormat.getDateTimeInstance()
            val suffix=when{
                !event.has("DisplayMs")->" · Routerzeit"
                event.optBoolean("Estimated")->" · geschätzt"
                else->" · Handyzeit"
            }
            ui.add(card,ui.label(formatter.format(Date(shown))+suffix,13f,ui.accent,true),0)
            if(kotlin.math.abs(shown-raw)>60000L)
                ui.add(card,ui.label("Original · "+formatter.format(Date(raw)),12f,ui.muted),4)
            if(s.optJSONObject("Info")?.optJSONArray("Resolved")?.optBoolean(i)==true)
                ui.add(card,ui.label("Behoben",13f,ui.success,true),6)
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
