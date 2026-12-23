package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.graphics.Canvas
import android.graphics.Paint
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.View
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.time.LocalTime
import java.time.format.DateTimeFormatter
import java.util.concurrent.Executors

internal object NetworkFormat {
    fun rate(kbps:Long):String=when{
        kbps<0 -> "–"
        kbps<1000 -> "$kbps kbit/s"
        else -> "%.1f Mbit/s".format(kbps/1000.0)
    }
    fun unit(n:Int,s:String)=if(n<0)"–" else "$n $s"
    fun key(text:String)=text.trim().lowercase().takeIf{it.matches(Regex("[a-f0-9]{64}"))}
    fun cap(text:String)=text.trim().toIntOrNull()?.takeIf{it in 2..2000}
}

class NetworkActivity:Activity(){
    private lateinit var ui:BlueUi
    private lateinit var client:Operations
    private lateinit var status:TextView
    private lateinit var body:LinearLayout
    private lateinit var scroll:ScrollView
    private val worker=Executors.newSingleThreadExecutor()
    private val main=Handler(Looper.getMainLooper())
    private val houses=listOf("1","2")
    private val data=mutableMapOf<String,JSONObject>()
    private val failures=mutableMapOf<String,String>()
    private var selected="1"
    private var tab=0
    private var busy=false
    private var foreground=false
    private var notice=""
    private val timer=Runnable{refresh()}
    private fun JSONObject.rows(key:String):List<JSONObject>{
        val a=optJSONArray(key)?:return emptyList()
        return List(a.length()){a.getJSONObject(it)}
    }
    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        ui=BlueUi(this,dark)
        client=Operations(this)
        val root=ui.root()
        scroll=root.parent as ScrollView
        ui.add(root,ui.button("Zurück zu Master"){finish()},0)
        ui.add(root,ui.brand("G5TC   /   BEIDE HÄUSER"),18)
        ui.add(root,ui.label("Netzwerkzentrale",26f,bold=true),4)
        status=ui.label("Verbindungen prüfen …",13f,ui.muted)
        ui.add(root,status)
        body=ui.column()
        ui.add(root,body)
    }
    override fun onResume(){super.onResume();foreground=true;refresh()}
    override fun onPause(){foreground=false;main.removeCallbacks(timer);super.onPause()}
    override fun onDestroy(){worker.shutdownNow();super.onDestroy()}
    private fun refresh(command:JSONObject?=null){
        if(busy){
            if(command!=null)Toast.makeText(this,"Abruf läuft. Aktion erneut auswählen.",Toast.LENGTH_LONG).show()
            return
        }
        main.removeCallbacks(timer)
        busy=true
        val h=selected
        if(command!=null){status.text="Haus $h · Auftrag wird geprüft …";notice=""}
        worker.execute{
            val results=mutableMapOf<String,JSONObject>()
            val errors=mutableMapOf<String,String>()
            val outcome=command?.let{
                runCatching{client.request(h,"network-change",JSONObject().put("Net",it))}
                    .fold({"Haus $h · Auftrag angenommen"},{e->e.message?:"Ausführung unklar. Status prüfen."})
            }
            for(site in houses.sortedBy{if(it==h)0 else 1}){
                try{results[site]=client.request(site,"network").getJSONObject("Network")}
                catch(e:Exception){errors[site]=e.message?:"Verbindung prüfen"}
            }
            main.post{
                if(isDestroyed||isFinishing)return@post
                busy=false
                if(outcome!=null){
                    notice=outcome
                    if(foreground)Toast.makeText(this,outcome,Toast.LENGTH_LONG).show()
                }
                data.clear();data.putAll(results)
                failures.clear();failures.putAll(errors)
                if(foreground){
                    val now=LocalTime.now().format(DateTimeFormatter.ofPattern("HH:mm:ss"))
                    status.text=listOf("$now · ${results.size}/2 erreichbar",notice).filter{it.isNotBlank()}.joinToString("\n")
                    draw()
                    main.postDelayed(timer,if(errors.isEmpty())12000L else 30000L)
                }
            }
        }
    }
    private fun card(title:String,focus:Boolean=false):LinearLayout{
        val c=ui.card(focus)
        ui.add(body,c,14);ui.add(c,ui.label(title,18f,if(focus)ui.accent else ui.ink,true),0)
        return c
    }
    private fun text(c:LinearLayout,s:String,color:Int=ui.muted){
        ui.add(c,ui.label(s,14f,color),6)
    }
    private fun tabs(labels:List<String>,n:Int,fn:(Int)->Unit){
        val t=ui.tabs(labels,n,fn)
        for(i in labels.indices)(t.getChildAt(i) as Button).apply{
            minWidth=0;minimumWidth=0;textSize=13f;setPadding(0,ui.dp(8),0,ui.dp(8))
        }
        ui.add(body,t)
    }
    private fun draw(){
        val y=scroll.scrollY
        body.removeAllViews()
        tabs(listOf("Karte","Funk","Schutz","Kopien"),tab){tab=it;draw()}
        if(tab==0)map()
        if(tab==1)compare()
        tabs(listOf("Haus 1","Haus 2"),selected.toInt()-1){selected=houses[it];draw()}
        val v=data[selected]
        if(v==null){
            text(body,(failures[selected]?:"Kein Abruf")+"\nHome Manager 0.9.0 auf dem Ziel und bei Weiterleitung auch auf dem Zugangsrouter erforderlich.",ui.warning)
        }else{
            val mode=v.optString("Mode")
            if(mode.isNotEmpty()){
                val c=card("Aktive Sitzung")
                text(c,mode,ui.warning)
                button(c,"Sitzung beenden","stop","Temporäre Regeln zurücknehmen.")
            }
            when(tab){
                0->devices(v)
                1->monitor(v)
                2->security(v)
                3->copies(v)
            }
        }
        ui.add(body,ui.button("Neu laden"){notice="";refresh()})
        scroll.post{scroll.scrollTo(0,y)}
    }
    private fun map(){
        val c=card("Standorte",true)
        val peer=houses.mapNotNull{data[it]?.optJSONObject("Now")?.optInt("Peer",-1)}.firstOrNull{it>=0}
        val sync=houses.all{data[it]?.optBoolean("Synced")==true}
        val link=if(sync)ui.success else ui.muted
        val chart=object:View(this){
            override fun onDraw(canvas:Canvas){
                val p=Paint(Paint.ANTI_ALIAS_FLAG)
                val w=width.toFloat()
                val y=height*.45f
                p.strokeWidth=ui.dp(2).toFloat();p.color=link
                canvas.drawLine(w*.17f,y,w*.83f,y,p)
                for(i in 0..1){
                    val x=w*(if(i==0).17f else .83f)
                    p.color=if(data[houses[i]]!=null)ui.accent else ui.muted
                    p.style=Paint.Style.FILL
                    canvas.drawRoundRect(x-23.dp,y-12.dp,x+23.dp,y+12.dp,5.dp,5.dp,p)
                    for(side in listOf(-1,1))canvas.drawLine(x+side*16.dp,y-9.dp,x+side*19.dp,y-23.dp,p)
                    p.color=ui.bg
                    for(j in -1..1)canvas.drawCircle(x+9.dp*j,y,2.dp,p)
                    p.color=ui.ink;p.textSize=13.dp;p.textAlign=Paint.Align.CENTER
                    canvas.drawText("Haus ${i+1}",x,y+34.dp,p)
                    val num=data[houses[i]]?.rows("Devices")?.size
                    p.color=ui.muted;p.textSize=11.dp
                    canvas.drawText(if(num==null)"Offline" else "$num Geräte",x,y+51.dp,p)
                }
                p.color=link;p.textSize=12.dp
                canvas.drawText("Tailscale",w*.5f,y-9.dp,p)
                canvas.drawText(peer?.let{"$it ms"}?:"–",w*.5f,y+19.dp,p)
            }
        }
        chart.contentDescription="Verbindung der beiden Häuser über Tailscale"
        c.addView(chart,LinearLayout.LayoutParams(-1,ui.dp(113)))
        text(c,if(sync)"Geräteabgleich bestätigt" else "Abgleich nicht beidseitig bestätigt",link)
    }
    private val Int.dp:Float get()=ui.dp(this).toFloat()
    private fun labelFor(d:JSONObject):String{
        val mac=d.optString("MAC")
        val alias=getSharedPreferences("local_device_aliases",MODE_PRIVATE).getString("mac:$selected:$mac","").orEmpty()
        return alias.ifBlank{d.optString("Name").ifBlank{mac}}
    }
    private fun deviceTree(c:LinearLayout,v:JSONObject,rows:List<JSONObject>){
        if(rows.isEmpty()){
            text(c,"Noch keine Geräte gemeldet. Die Ansicht aktualisiert sich automatisch.")
            return
        }
        val strip=LinearLayout(this)
        val horizontal=HorizontalScrollView(this).apply{isHorizontalScrollBarEnabled=true;addView(strip)}
        val offset=treeOffsets[selected]?:0
        val h=selected
        horizontal.setOnScrollChangeListener{_,x,_,_,_->treeOffsets[h]=x}
        horizontal.post{horizontal.scrollTo(offset,0)}
        rows.forEachIndexed{i,d->
            val name=labelFor(d)
            val color=when{
                d.optBoolean("Blocked")->ui.danger
                d.optBoolean("Active")->ui.success
                else->ui.muted
            }
            val cell=ui.column()
            val icon=object:View(this){
                override fun onDraw(canvas:Canvas){
                    val p=Paint(Paint.ANTI_ALIAS_FLAG).apply{strokeWidth=2.dp;style=Paint.Style.STROKE}
                    val x=width*.5f
                    p.color=ui.muted
                    canvas.drawLine(if(i==0)x else 0f,9.dp,if(i==rows.lastIndex)x else width.toFloat(),9.dp,p)
                    canvas.drawLine(x,9.dp,x,24.dp,p)
                    p.color=color
                    if(d.optBoolean("Paired")){
                        canvas.drawRoundRect(x-16.dp,24.dp,x+16.dp,45.dp,3.dp,3.dp,p)
                        canvas.drawLine(x,45.dp,x,50.dp,p)
                        canvas.drawLine(x-8.dp,50.dp,x+8.dp,50.dp,p)
                    }else{
                        canvas.drawRoundRect(x-10.dp,24.dp,x+10.dp,51.dp,4.dp,4.dp,p)
                        canvas.drawLine(x-3.dp,47.dp,x+3.dp,47.dp,p)
                    }
                    p.style=Paint.Style.FILL
                    canvas.drawCircle(x+12.dp,25.dp,4.dp,p)
                }
            }
            cell.addView(icon,LinearLayout.LayoutParams(-1,ui.dp(55)))
            val title=ui.label(name,12f,color,true).apply{gravity=android.view.Gravity.CENTER;maxLines=1;ellipsize=android.text.TextUtils.TruncateAt.END}
            ui.add(cell,title,0)
            cell.contentDescription="Gerät $name verwalten"
            cell.setOnClickListener{deviceDialog(v,d,name)}
            strip.addView(cell,LinearLayout.LayoutParams(ui.dp(93),-2))
        }
        ui.add(c,horizontal)
    }
    private val treeOffsets=mutableMapOf<String,Int>()
    private fun devices(v:JSONObject){
        val rows=v.rows("Devices")
        val c=card("Geräte · Haus $selected")
        text(c,"${rows.count{it.optBoolean("Active")}} aktuell erkannt · ${rows.size} sichtbar")
        deviceTree(c,v,rows)
        text(c,if(v.optBoolean("Accounting"))"Schätzwerte aus WLAN- oder aktiven IPv4-Zählern. – bedeutet keine Messung." else "Keine verwertbaren Verbindungszähler. WLAN-Zuordnung nur bei bestätigter Station.")
        val groups=rows.groupBy{it.optString("Link").ifBlank{"LAN oder Zuordnung offen"}}
        for((group,devices) in groups){
            ui.add(body,ui.brand("G5TC   /   $group"),20)
            for(d in devices.sortedByDescending{it.optBoolean("Active")}){
                val mac=d.optString("MAC")
                val name=labelFor(d)
                val row=ui.card()
                ui.add(body,row,7)
                val active=d.optBoolean("Active")
                val block=d.optBoolean("Blocked")
                val state=if(block)"Gesperrt" else if(active)"Aktiv" else "Zuletzt gesehen"
                val trust=if(d.optBoolean("Known"))"bekannt" else "unbestätigt"
                ui.add(row,ui.label("$state · $trust",12f,if(block)ui.danger else if(active)ui.success else ui.muted,true),0)
                ui.add(row,ui.label(name,17f,ui.ink,true),3)
                text(row,listOf(d.optString("IP"),d.optString("Signal")).filter{it.isNotBlank()}.joinToString(" · ").ifBlank{mac})
                text(row,"↓ "+NetworkFormat.rate(d.optLong("Down",-1))+"   ↑ "+NetworkFormat.rate(d.optLong("Up",-1)),ui.accent)
                d.optJSONObject("Computer")?.let{pc->
                    text(row,pc.optString("Name")+" · "+pc.optString("OS")+if(pc.optBoolean("Online"))" · online" else " · offline")
                    text(row,"RAM frei ${pc.optLong("RAMMiB")} MiB · C frei ${pc.optLong("FreeMiB")} MiB")
                    if(pc.optString("Result").isNotBlank())text(row,pc.optString("Result"),ui.warning)
                }
                ui.add(row,ui.button("Verwalten"){deviceDialog(v,d,name)})
            }
        }
        ui.add(body,ui.button("Wake-on-LAN öffnen"){
            startActivity(Intent(this,MasterActivity::class.java).putExtra("showWol",true))
        })
        toggle(c,"Partner darf über dieses Haus surfen","exit",v,"Exit","Nur für eine bestätigte IPv4-Sitzung des gekoppelten Routers. Dafür müssen beide Router WireGuard unterstützen.")
        text(c,"Werkzeuge gefunden · wg "+yes(v,"WG")+" · tc "+yes(v,"TC")+" · Kernelprüfung beim Start")
    }
    private fun yes(v:JSONObject,k:String)=if(v.optBoolean(k))"ja" else "nein"
    private fun deviceDialog(v:JSONObject,d:JSONObject,name:String){
        val choices=mutableListOf<Pair<String,()->Unit>>()
        fun action(title:String,kind:String,desc:String,enable:Boolean=true){
            choices.add(title to {confirm(title,"$name · ${d.optString("MAC")}\n$desc",kind,d,enable)})
        }
        if(d.optBoolean("Known"))action("Vertrauen entfernen","trust","Gerät wieder als unbekannt einstufen.",false)
        else action("Als bekannt markieren","trust","Diese MAC-Adresse wird von der automatischen Sperre ausgenommen.")
        if(d.optBoolean("Blocked"))action("Freigeben","unblock","Temporäre Sperre beenden.")
        else action("Weiterleitung 15 Min. sperren","block","Unterbricht gerouteten IPv4- und IPv6-Verkehr. Geräte im gleichen LAN können weiterhin erreichbar sein.")
        if(v.optString("Mode").isEmpty()){
            choices.add("Gaming · 15 Min." to {gaming(d)})
            val other=if(selected=="1")"2" else "1"
            action("Internet über Haus $other","route","Experiment für 15 Min. Nur öffentliche IPv4-Ziele. IPv6 und lokales DNS bleiben hier. Bei Abbruch gilt wieder der normale Anschluss. Bestehende Verbindungen können abbrechen.")
        }
        if(d.optBoolean("Paired")){
            action("Windows sperren","pc-lock","Der PC-Agent muss aktiv sein.")
            action("Windows herunterfahren","pc-shutdown","Nur bei lokaler Freigabe am PC. Ungespeicherte Arbeit vorher sichern.")
            action("Warteschlange leeren","pc-cancel","Bereits abgerufene Befehle können nicht zurückgenommen werden.")
            action("PC entkoppeln","pc-remove","Zugriff des PC-Agenten beenden.")
        }else choices.add("Windows koppeln" to {pair(d)})
        AlertDialog.Builder(this).setTitle("$name · Haus $selected").setItems(choices.map{it.first}.toTypedArray()){_,i->choices[i].second()}.setNegativeButton("Schließen",null).show()
    }
    private fun pair(d:JSONObject){
        val input=EditText(this).apply{hint="64-stelliger Kopplungscode"}
        val pin=Vault(this).fingerprint(Sites.all.first{it.id==selected})
        AlertDialog.Builder(this).setTitle("Windows-Agent · Haus $selected")
            .setMessage("Router-Fingerabdruck für den PC\n${pin?:"Router zuerst lokal koppeln"}\n\nHier nur den öffentlichen Code des Agenten eingeben.")
            .setView(input).setPositiveButton("Weiter"){_,_->
                val key=NetworkFormat.key(input.text.toString())
                if(key!=null)confirm("PC koppeln",d.optString("MAC"),"pc-pair",d,params=JSONObject().put("Hash",key))
                else Toast.makeText(this,"Ungültiger Code",Toast.LENGTH_LONG).show()
            }.setNegativeButton("Abbrechen",null).show()
    }
    private fun gaming(d:JSONObject){
        val panel=ui.column()
        fun field(title:String)=EditText(this).apply{inputType=InputType.TYPE_CLASS_NUMBER;hint=title;panel.addView(this)}
        val down=field("Download Mbit/s");val up=field("Upload Mbit/s")
        AlertDialog.Builder(this).setTitle("Gaming · 15 Minuten").setMessage("Gesamtlimits pro Richtung, 2–2000 Mbit/s. Unterhalb der stabilen Bandbreite wählen.").setView(panel)
            .setPositiveButton("Weiter"){_,_->
                val a=NetworkFormat.cap(down.text.toString());val b=NetworkFormat.cap(up.text.toString())
                if(a!=null&&b!=null)confirm("Gaming aktivieren","Gesamtes Haus auf ↓ $a / ↑ $b Mbit/s begrenzen. IPv4 von ${d.optString("IP")} priorisieren. Auch lokaler Verkehr über die LAN-Brücke kann betroffen sein.","game",d,params=JSONObject().put("Down",a).put("Up",b))
                else Toast.makeText(this,"Werte zwischen 2 und 2000 erforderlich",Toast.LENGTH_LONG).show()
            }.setNegativeButton("Abbrechen",null).show()
    }
    private fun confirm(title:String,desc:String,kind:String,d:JSONObject?=null,enable:Boolean=true,params:JSONObject=JSONObject()){
        val h=selected
        AlertDialog.Builder(this).setTitle("Haus $h · $title").setMessage(desc).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Bestätigen"){_,_->
                if(selected==h){
                    val q=params.put("Kind",kind).put("Confirm",true).put("Enable",enable)
                    if(d!=null)q.put("MAC",d.optString("MAC")).put("IP",d.optString("IP"))
                    refresh(q)
                }
            }.show()
    }
    private fun button(c:LinearLayout,label:String,k:String,info:String,enable:Boolean=true){
        ui.add(c,ui.button(label){confirm(label,info,k,enable=enable)})
    }
    private fun toggle(c:LinearLayout,label:String,k:String,v:JSONObject,flag:String,detail:String){
        val on=v.optBoolean(flag)
        text(c,label+" · "+if(on)"an" else "aus",if(on)ui.success else ui.muted)
        button(c,if(on)"Ausschalten" else "Einschalten",k,if(on)"$label deaktivieren" else detail,!on)
    }
    private fun compare(){
        val c=card("Anschlüsse im Vergleich",true)
        for(h in houses){
            val p=data[h]?.optJSONObject("Now")
            if(p==null){text(c,"Haus $h · kein Messwert");continue}
            text(c,"Haus $h   ↓ "+NetworkFormat.rate(p.optLong("Down",-1))+"   ↑ "+NetworkFormat.rate(p.optLong("Up",-1)),ui.ink)
            text(c,"Ping "+NetworkFormat.unit(p.optInt("Ping",-1),"ms")+" · Verlust "+NetworkFormat.unit(p.optInt("Loss",-1),"%"))
        }
        text(c,"Aktueller WAN-Verkehr. Die maximale Anschlussgeschwindigkeit wird hier nicht getestet.")
    }
    private fun monitor(v:JSONObject){
        val c=card("Mobilfunk · Haus $selected")
        val p=v.optJSONObject("Now")?:return
        for((name,key) in listOf("Schnittstelle" to "WAN","Band" to "Band","Zelle" to "Cell","RSRP" to "RSRP","RSRQ" to "RSRQ","SINR / SNR" to "SINR")){
            text(c,name+"   "+p.optString(key).ifBlank{"–"})
        }
        text(c,"Rohwerte der Firmware · Jitter "+NetworkFormat.unit(p.optInt("Jitter",-1),"ms"))
        if(v.optString("Hint").isNotBlank())text(c,v.optString("Hint"),ui.warning)
        toggle(c,"Langzeitmessung","monitor",v,"Monitor","Jede Minute ICMP an 1.1.1.1 und den Partner. Alle 10 Minuten eine lokale Stichprobe, bis zu 30 Tage.")
        val trend=v.rows("Trend")
        if(trend.size>=2){
            val graph=card("Letzte 144 Stichproben")
            for((name,key) in listOf("Download · kbit/s" to "Down","Ping · ms" to "Ping")){
                val series=trend.map{it.optInt(key,-1)}
                val peak=series.maxOrNull()?:-1
                if(peak<0)continue
                text(graph,"$name · Spitze $peak")
                graph.addView(object:View(this){
                    override fun onDraw(canvas:Canvas){
                        val paint=Paint(Paint.ANTI_ALIAS_FLAG).apply{color=ui.accent;strokeWidth=2.dp}
                        fun x(i:Int)=width*i.toFloat()/(series.size-1)
                        fun y(i:Int)=height-3.dp-(height-6.dp)*series[i].toFloat()/maxOf(1,peak)
                        for(i in series.indices)if(series[i]>=0){
                            canvas.drawPoint(x(i),y(i),paint)
                            if(i>0&&series[i-1]>=0&&trend[i].optLong("At")-trend[i-1].optLong("At") in 1L..900L)
                                canvas.drawLine(x(i-1),y(i-1),x(i),y(i),paint)
                        }
                    }
                },LinearLayout.LayoutParams(-1,ui.dp(64)))
            }
        }
        for(r in v.rows("Periods")){
            val days=r.optInt("Days")
            val box=card(if(days==1)"24 Stunden" else "$days Tage")
            text(box,"${r.optInt("Samples")} Stichproben · ${r.optInt("Changes")} Zellwechsel")
            text(box,"Ø ↓ "+NetworkFormat.rate(r.optLong("Down",-1))+"   ↑ "+NetworkFormat.rate(r.optLong("Up",-1)))
            text(box,"Ping "+NetworkFormat.unit(r.optInt("Ping",-1),"ms")+" · Jitter "+NetworkFormat.unit(r.optInt("Jitter",-1),"ms")+" · Verlust "+NetworkFormat.unit(r.optInt("Loss",-1),"%"))
        }
    }
    private fun security(v:JSONObject){
        val c=card("Sicherheitscenter")
        text(c,"${v.rows("Devices").count{!it.optBoolean("Known")}} unbestätigt · ${v.rows("Devices").count{it.optBoolean("Blocked")}} gesperrt")
        toggle(c,"Auffälligkeiten melden","security",v,"Security","Neue Geräte, hohe Datenraten und auffällige DNS-Antworten lokal auswerten. Keine Domainnamen in den Meldungen.")
        if(v.optBoolean("Security")){
            text(c,v.optString("DNS").ifBlank{"Warte auf AdGuard"})
            toggle(c,"Neue Geräte 15 Min. sperren","auto",v,"AutoBlock","Alle aktuellen DHCP-Geräte werden als bekannt übernommen. Neue unbekannte MACs können auch legitime Geräte sein. Nur Weiterleitung, keine Isolation im LAN.")
        }
        val f=card("Letzte Fehlerdiagnose")
        text(f,v.optString("Fault").ifBlank{"Noch keine Fehlerdiagnose gespeichert."})
        text(f,"DNS-Prüfung, begrenzter AdGuard-Neustart und Partnerüberwachung unter Wartung → Regeln.")
        ui.add(f,ui.button("Regeln für Haus $selected"){startActivity(Intent(this,OpsActivity::class.java).putExtra("rules",selected))})
    }
    private fun copies(v:JSONObject){
        val c=card("Verschlüsselte Partnerkopie",true)
        text(c,"Haus $selected · ${v.optLong("Free")} MiB frei")
        text(c,v.optString("Received").takeIf{it.length==8}?.let{"Letzte Kopie · "+it.takeLast(2)+"."+it.substring(4,6)+"."+it.take(4)}?:"Noch keine Kopie empfangen",ui.ink)
        text(c,"Beide Häuser müssen zustimmen. Nur das letzte bestätigte Tagesarchiv wird übertragen. Vor dem Ersetzen bleiben die alte Kopie und die lokale Backup-Reserve erhalten.")
        toggle(c,"Partnerkopie","mirror",v,"Mirror","Eigenes verschlüsseltes Archiv für den Partner freigeben und seine Kopie stündlich prüfen. Deaktivieren lässt empfangene Kopien liegen.")
        if(v.optBoolean("Mirror")){
            text(c,v.optString("Copy").ifBlank{"Warte auf Prüfung"},ui.accent)
            button(c,"Jetzt abrufen","copy","Neueste bestätigte Sicherung vom Partner anfordern.")
        }
    }
}
