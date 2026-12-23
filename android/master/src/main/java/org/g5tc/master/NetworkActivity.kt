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
    fun signal(raw:String)=raw.trim().removeSuffix(" dBm").toIntOrNull()?.takeIf{it in -120..-2}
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
    override fun onResume(){super.onResume();foreground=true;if(!pairingDialog)refresh()}
    override fun onPause(){foreground=false;main.removeCallbacks(timer);super.onPause()}
    override fun onDestroy(){worker.shutdownNow();super.onDestroy()}
    private fun refresh(command:JSONObject?=null,batch:Map<String,JSONObject>?=null){
        if(busy){
            if(command!=null||batch!=null)Toast.makeText(this,"Abruf läuft. Aktion erneut auswählen.",Toast.LENGTH_LONG).show()
            return
        }
        main.removeCallbacks(timer)
        busy=true
        val h=selected
        val changes=batch?:command?.let{mapOf(h to it)}.orEmpty()
        if(changes.isNotEmpty()){status.text="Auftrag wird geprüft …";notice=""}
        worker.execute{
            val results=mutableMapOf<String,JSONObject>()
            val errors=mutableMapOf<String,String>()
            val outcome=changes.entries.joinToString("\n"){(target,op)->
                runCatching{client.request(target,"network-change",JSONObject().put("Net",op))}
                    .fold({"Haus $target · Auftrag angenommen"},{e->"Haus $target · "+(e.message?:"Ausführung unklar. Status prüfen.")})
            }.takeIf{it.isNotBlank()}
            for(site in houses.sortedBy{if(it==h)0 else 1}){
                try{
                    results[site]=runCatching{client.request(site,"network-game").getJSONObject("Network").put("SupportsPC",true)}
                        .recoverCatching{client.request(site,"network-roam").getJSONObject("Network").put("SupportsPC",true)}
                        .getOrElse{client.request(site,"network").getJSONObject("Network")}
                }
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
                    val probing=results[selected]?.optJSONObject("Game")?.optJSONObject("Probe")?.optBoolean("Running")==true
                    main.postDelayed(timer,if(tab==5&&probing)4000L else if(errors.isEmpty())12000L else 30000L)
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
            minWidth=0;minimumWidth=0;textSize=if(labels.size>=5)12f else 13f;setPadding(0,ui.dp(8),0,ui.dp(8))
        }
        ui.add(body,t)
    }
    private fun draw(){
        val y=scroll.scrollY
        body.removeAllViews()
        tabs(listOf("Karte","Funk","Schutz","Kopien","PCs"),if(tab==5)0 else tab){tab=it;scroll.scrollTo(0,0);draw()}
        if(tab==4){
            laptops()
            ui.add(body,ui.button("Neu laden"){notice="";refresh()})
            scroll.post{scroll.scrollTo(0,y)}
            return
        }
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
                5->gamePanel(v)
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
                val y=height*.43f
                p.strokeWidth=ui.dp(2).toFloat();p.color=link
                canvas.drawLine(w*.17f,y,w*.83f,y,p)
                for(i in 0..1){
                    val x=w*(if(i==0).17f else .83f)
                    p.color=if(data[houses[i]]!=null)ui.accent else ui.muted
                    p.style=Paint.Style.FILL
                    canvas.drawRoundRect(x-ui.dp(23),y-ui.dp(12),x+ui.dp(23),y+ui.dp(12),5.dp,5.dp,p)
                    for(side in listOf(-1,1))canvas.drawLine(x+side*16.dp,y-9.dp,x+side*19.dp,y-23.dp,p)
                    p.color=ui.bg
                    for(j in -1..1)canvas.drawCircle(x+9.dp*j,y,2.dp,p)
                    p.color=ui.ink;p.textSize=ui.dp(13).toFloat();p.textAlign=Paint.Align.CENTER
                    canvas.drawText("Haus ${i+1}",x,y+34.dp,p)
                    val num=data[houses[i]]?.rows("Devices")?.size
                    p.color=ui.muted;p.textSize=ui.dp(11).toFloat()
                    canvas.drawText(if(num==null)"Offline" else "$num Geräte",x,y+51.dp,p)
                }
                p.color=link;p.textSize=12.dp
                canvas.drawText("Tailscale",w*.5f,y-9.dp,p)
                canvas.drawText(peer?.let{"$it ms"}?:"–",w*.5f,y+19.dp,p)
            }
        }
        chart.contentDescription="Verbindung der beiden Häuser über Tailscale"
        c.addView(chart,LinearLayout.LayoutParams(-1,ui.dp(123)))
        text(c,if(sync)"Geräteabgleich bestätigt" else "Abgleich nicht beidseitig bestätigt",link)
    }
    private val Int.dp:Float get()=ui.dp(this).toFloat()
    private fun labelFor(d:JSONObject):String{
        val mac=d.optString("MAC")
        val alias=getSharedPreferences("local_device_aliases",MODE_PRIVATE).getString("mac:$selected:$mac","").orEmpty()
        return alias.ifBlank{d.optString("Name").ifBlank{mac}}
    }
    private val collapsed=mutableMapOf<String,Boolean>()
    private fun devices(v:JSONObject){
        val rows=v.rows("Devices")
        val c=card("G5TC · Haus $selected",true)
        val game=v.optJSONObject("Game")
        if(game!=null)ui.add(c,ui.button(if(game.optJSONObject("Active")!=null)"Gaming · Live-Werte" else "Gaming-Modus"){openGaming()})
        val active=rows.count{it.optBoolean("Active")}
        text(c,"$active aktuell erkannt · "+rows.size+" Geräte sichtbar")
        text(c,"Gerät antippen, um es zu verwalten. Empfang kommt vom WLAN-Zugangspunkt. Datenraten stehen unter ↓ und ↑.")
        val wifi=rows.count{it.optString("Link").isNotBlank()}
        val measured=rows.count{NetworkFormat.signal(it.optString("Signal"))!=null}
        val rates=rows.count{it.optLong("Up",-1)>=0||it.optLong("Down",-1)>=0}
        text(c,"WLAN direkt erkannt  $wifi   ·   mit dBm  $measured\nDatenrate messbar bei $rates von "+rows.size+" Geräten",ui.accent)
        if(game!=null)ui.add(c,ui.button("Messwerte prüfen"){
            val details=game.optString("Diagnostic").ifBlank{"Erste Messung läuft. Bitte nach zwei Aktualisierungen erneut öffnen."}
            AlertDialog.Builder(this).setTitle("Messquellen · Haus $selected")
                .setMessage(details+"\n\nUnter 1 kbit/s schließt Leerlauf ein. Die Quelle unter der Datenrate gibt an, welcher Zähler verwendet wurde. Fehlende Werte können durch Mesh, ausgelagerte Datenströme oder fehlende Zähler entstehen. Für einen Vergleich einen neuen Download am Gerät starten und zwei Aktualisierungen abwarten.")
                .setPositiveButton("Schließen",null).show()
        })
        when(v.optString("Traffic")){
            "off"->{
                text(c,"IPv4-Zähler aus. Für Geräte ohne WLAN-Zähler kannst du eine Messung starten und dann am Gerät einen neuen Download öffnen.")
                button(c,"IPv4-Datenrate 15 Min. messen","traffic-trial","Aktiviert für neue Verbindungen im ganzen Haus vorübergehend Byte- und Paketzähler. Benötigt zusätzlichen Arbeitsspeicher. Die WLAN-Signalstärke bleibt davon unabhängig.")
            }
            "trial"->{
                text(c,"IPv4-Messung aktiv. Neue Übertragung starten und zwei Aktualisierungen abwarten. Die Messung endet nach 15 Minuten.",ui.success)
                button(c,"Messung beenden","traffic-trial","Die vom Home Manager aktivierten Zähler wieder ausschalten.",false)
            }
            "missing"->text(c,"Keine nutzbare IPv4-Zählerschnittstelle. WLAN-Werte hängen vom Zugangspunkt ab.")
            "present"->text(c,"IPv4-Zähler aktiv. Der Router erfasst eventuell nur einen Teil des Datenverkehrs.")
        }
        val groups=rows.groupBy{d->when{
            d.optBoolean("Blocked")->"Gesperrt"
            !d.optBoolean("Active")->"Zuletzt gesehen"
            d.optString("Link").isNotBlank()->"WLAN · "+d.optString("Link")
            else->"Verbindung unbekannt"
        }}
        val ordered=groups.keys.sortedBy{when(it){"Gesperrt"->0;"Verbindung unbekannt"->2;"Zuletzt gesehen"->3;else->1}}
        for(group in ordered){
            val list=groups.getValue(group).sortedBy{labelFor(it).lowercase()}
            val key="$selected/$group"
            val closed=collapsed[key]?: (group=="Zuletzt gesehen"&&active>0)
            ui.add(body,ui.button((if(closed)"▸  " else "▾  ")+group+"   ·   "+list.size){
                collapsed[key]=!closed;draw()
            }.apply{gravity=android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL},12)
            if(closed)continue
            if(group=="Verbindung unbekannt")text(body,"Keine direkte WLAN-Zuordnung. Bei LAN oder externem Mesh kann der Router den Geräteempfang nicht messen.")
            for((index,d) in list.withIndex()){
                val name=labelFor(d)
                val mac=d.optString("MAC")
                val line=LinearLayout(this)
                val color=when{d.optBoolean("Blocked")->ui.danger;d.optBoolean("Active")->ui.success;else->ui.muted}
                val stem=object:View(this){
                    override fun onDraw(canvas:Canvas){
                        val p=Paint(Paint.ANTI_ALIAS_FLAG).apply{strokeWidth=1.dp;this.color=ui.muted;alpha=130}
                        val y=height*.5f
                        canvas.drawLine(8.dp,0f,8.dp,if(index==list.lastIndex)y else height.toFloat(),p)
                        canvas.drawLine(8.dp,y,width.toFloat(),y,p)
                        p.color=color;p.alpha=255
                        canvas.drawCircle(8.dp,y,4.dp,p)
                    }
                }
                line.addView(stem,LinearLayout.LayoutParams(ui.dp(22),-1))
                val row=ui.card()
                line.addView(row,LinearLayout.LayoutParams(0,-2,1f).apply{topMargin=ui.dp(6)})
                ui.add(body,line,0)
                val trust=if(d.optBoolean("Known"))"bekannt" else "unbestätigt"
                ui.add(row,ui.label(name,16f,ui.ink,true),0)
                ui.add(row,ui.label(d.optString("IP").ifBlank{mac}+"  ·  "+trust,12f,color),3)
                val signal=NetworkFormat.signal(d.optString("Signal"))
                if(signal!=null){
                    val bars=when{signal>=-55->4;signal>=-67->3;signal>=-75->2;else->1}
                    val label=listOf("","schwach","mäßig","gut","sehr gut")[bars]
                    val meter=LinearLayout(this).apply{gravity=android.view.Gravity.CENTER_VERTICAL}
                    val glyph=object:View(this){
                        override fun onDraw(canvas:Canvas){
                            val p=Paint(Paint.ANTI_ALIAS_FLAG)
                            for(i in 0..3){
                                p.color=if(i<bars){if(bars<2)ui.warning else ui.success}else ui.muted
                                p.alpha=if(i<bars)255 else 65
                                canvas.drawRoundRect((i*6).dp,(12-i*4).dp,(4+i*6).dp,16.dp,1.dp,1.dp,p)
                            }
                        }
                    }
                    meter.addView(glyph,LinearLayout.LayoutParams(ui.dp(30),ui.dp(16)))
                    meter.addView(ui.label("$signal dBm · $label",13f,ui.ink))
                    ui.add(row,meter,6)
                }else if(d.optString("Link").isNotBlank())text(row,"WLAN · kein Empfangswert vom Router")
                val speeds=listOf("↓" to "Down","↑" to "Up").mapNotNull{(arrow,key)->
                    d.optLong(key,-1).takeIf{it>=0}?.let{arrow+" "+(if(it==0L)"<1 kbit/s" else NetworkFormat.rate(it))}
                }
                if(speeds.isNotEmpty())text(row,speeds.joinToString("   "),ui.accent)
                else if(d.optBoolean("Active"))text(row,"Keine Datenrate gemessen")
                val source=game?.optJSONObject("Sources")?.optString(mac).orEmpty()
                if(source.isNotEmpty()&&(speeds.isNotEmpty()||d.optBoolean("Active")))ui.add(row,ui.label(source,12f,ui.muted),3)
                d.optJSONObject("Computer")?.let{pc->
                    text(row,pc.optString("Name")+" · "+pc.optString("OS")+if(pc.optBoolean("Online"))" · online" else " · offline")
                    text(row,"RAM frei "+pc.optLong("RAMMiB")+" MiB · C frei "+pc.optLong("FreeMiB")+" MiB")
                    if(pc.optString("Result").isNotBlank())text(row,pc.optString("Result"),ui.warning)
                }
                row.isFocusable=true
                row.setOnClickListener{deviceDialog(v,d,name)}
                ui.add(row,ui.label("Verwalten   ›",13f,ui.accent,true),6)
            }
        }
        val exit=card("Internetzugang für den Partner")
        val partner=if(selected=="1")"2" else "1"
        text(exit,"Nach Freigabe kannst du in Haus $partner bei einem Gerät „Internet über Haus $selected“ wählen. Für 15 Minuten laufen dessen öffentliche IPv4-Verbindungen über diesen Anschluss. IPv6 und lokales DNS bleiben im Ursprungshaus.")
        toggle(exit,"Partner darf über dieses Haus surfen","exit",v,"Exit","Haus $partner darf eine Sitzung über Haus $selected anfragen. Beide Router benötigen WireGuard. Die Freigabe allein startet keine Sitzung.")
        text(exit,"Werkzeuge gefunden · wg "+yes(v,"WG")+" · tc "+yes(v,"TC")+" · Kernelprüfung beim Start")
        ui.add(body,ui.button("Wake-on-LAN öffnen"){
            startActivity(Intent(this,MasterActivity::class.java).putExtra("showWol",true))
        })
    }
    private var pairingDialog=false
    private fun routerProfile(){
        val vault=Vault(this)
        val sites=houses.map{h->Sites.all.first{it.id==h}}
        val pins=sites.map{NetworkFormat.key(vault.fingerprint(it).orEmpty()).orEmpty()}
        if(pins.any{it.isBlank()}||pins[0]==pins[1]){
            Toast.makeText(this,"Bitte zuerst beide Router in Master koppeln.",Toast.LENGTH_LONG).show()
            return
        }
        val fields=sites.flatMapIndexed{i,s->listOf(pins[i],vault.remoteAddress(s)?.takeIf{TailnetIPv4.valid(it)}?:"-")}
        val profile="G5P1|"+fields.joinToString("|")
        AlertDialog.Builder(this).setTitle("Routerprofil für Windows")
            .setMessage("Nur an den eigenen PC übertragen. Vergleiche die ersten 12 Zeichen am Laptop.\n\nHaus 1   "+pins[0].take(12)+"\nHaus 2   "+pins[1].take(12)+"\n\nEnthält Zertifikat-Fingerabdrücke und hinterlegte Tailscale-Adressen. Die Admin-Schlüssel bleiben hier.")
            .setPositiveButton("Kopieren"){_,_->
                getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(android.content.ClipData.newPlainText("Routerprofil",profile))
            }.setNeutralButton("Teilen"){_,_->
                startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT,profile),"An eigenen Laptop senden"))
            }.setNegativeButton("Schließen",null).show()
    }
    private fun laptopOp(kind:String,id:String)=JSONObject().put("Kind","laptop-"+kind).put("Laptop",id).put("Confirm",true)
    override fun onActivityResult(requestCode:Int,resultCode:Int,result:Intent?){
        super.onActivityResult(requestCode,resultCode,result)
        if(requestCode!=782)return
        tab=4
        if(resultCode!=RESULT_OK)return
        val pair=LaptopPairing.parse(result?.getStringExtra(QrScannerActivity.RESULT_PAYLOAD).orEmpty())
        if(pair==null){Toast.makeText(this,"Ungültiger Laptop-Code",Toast.LENGTH_LONG).show();return}
        val targets=houses.filter{data[it]?.optBoolean("SupportsPC")==true}
        if(targets.isEmpty()){Toast.makeText(this,"Routerstatus neu laden und erneut scannen.",Toast.LENGTH_LONG).show();return}
        val detail=if(pair.tail.isBlank())"Nur im Heimnetz. Eine frühere Tailscale-Freigabe wird für die gewählten Häuser entfernt."
            else "Auch unterwegs über Tailscale von "+pair.tail+" zulassen. Der PC erhält keine Admin-Rechte."
        val ops=targets.associateWith{h->laptopOp("pair",pair.id).put("Hash",if(h=="1")pair.first else pair.second).put("IP",pair.tail)}
        laptopConfirm("Laptop koppeln","Stimmt die ID "+pair.id.take(12)+" mit dem Laptop überein?\n\n"+detail+
            if(targets.size<2)"\n\nNur ein Haus erreichbar oder aktuell. Für das zweite später erneut scannen." else "",ops)
    }
    private fun laptopConfirm(title:String,detail:String,ops:Map<String,JSONObject>){
        pairingDialog=true
        main.removeCallbacks(timer)
        AlertDialog.Builder(this).setTitle(title).setMessage(ops.keys.joinToString(" + "){"Haus $it"}+"\n\n"+detail)
            .setPositiveButton("Bestätigen"){_,_->refresh(batch=ops)}
            .setNegativeButton("Abbrechen",null)
            .setOnDismissListener{pairingDialog=false;if(foreground&&!busy)main.postDelayed(timer,12000L)}.show()
    }
    private fun laptops(){
        val supported=houses.filter{data[it]?.optBoolean("SupportsPC")==true}
        val joined=houses.flatMap{h->data[h]?.rows("Laptops").orEmpty().map{h to it}}.groupBy{it.second.optString("ID")}
        if(supported.size<2)text(body,"Für beide Standorte muss Home Manager ab 0.9.1 auf beiden Seiten erreichbar sein. Fehlend "+(houses-supported.toSet()).joinToString{"Haus $it"},ui.warning)
        for((id,entries) in joined){
            val (h,v)=entries.minByOrNull{it.second.optLong("Age",-1).takeIf{ms->ms>=0}?:Long.MAX_VALUE}?:continue
            val online=v.optBoolean("Online")
            val title=v.optString("Name").ifBlank{"Laptop "+id.take(12)}
            val c=card(title,online)
            val link=v.optString("Link")
            val place=if(link=="Tailscale")"Unterwegs über Haus $h" else "Haus $h · $link"
            val age=v.optLong("Age",-1)
            text(c,when{
                online->"$place · online"
                age<0->"Gekoppelt · warte auf Agent"
                else->"Letzte Meldung vor "+age/1000+" s · $place"
            },if(online)ui.success else ui.muted)
            val prev=v.optString("Previous")
            if(prev in houses)text(c,"Vorher Haus $prev")
            text(c,"ID "+id.take(12)+" · "+entries.joinToString(" + "){"Haus "+it.first}+" gekoppelt")
            if(entries.size<2)text(c,"Nur eine Kopplung sichtbar. Für beide Häuser Verbindung prüfen und bei Bedarf neu scannen.",ui.warning)
            if(entries.any{it.second.optString("Tail").isNotBlank()})text(c,"Tailscale erlaubt für "+entries.map{it.second.optString("Tail")}.filter{it.isNotBlank()}.distinct().joinToString())
            if(age>=0){
                val metrics=mutableListOf(v.optString("OS").replace('-',' '))
                if(v.optInt("CPU",-1)>=0)metrics.add("CPU "+v.optInt("CPU")+" %")
                if(v.optInt("Battery",-1)>=0)metrics.add("Akku "+v.optInt("Battery")+" %"+if(v.optBoolean("Charging"))" am Netz" else "")
                text(c,metrics.joinToString(" · "),ui.ink)
                fun gib(k:String)="%.1f".format(v.optLong(k)/1024.0)
                text(c,"RAM frei "+gib("RAMMiB")+" / "+gib("TotalMiB")+" GiB\nSystemlaufwerk frei "+gib("FreeMiB")+" GiB")
            }
            val result=v.optString("Result")
            if(result.isNotBlank())text(c,result,ui.accent)
            fun command(label:String,kind:String,desc:String){
                ui.add(c,ui.button(label){laptopConfirm(label,"$title\n$desc",mapOf(h to laptopOp(kind,id)))})
            }
            if(online){
                if(v.optBoolean("Lock"))command("Windows sperren","lock","Sperrt die aktive Sitzung.")
                if(v.optBoolean("Power"))command("Herunterfahren anfragen","shutdown","Am Laptop innerhalb von 15 Sekunden bestätigen.")
                if(result=="Auftrag ausstehend")command("Auftrag abbrechen","cancel","Nur vor dem Abruf durch Windows möglich.")
            }
            ui.add(c,ui.button("Laptop entkoppeln"){laptopConfirm("Laptop entkoppeln","$title · Nur die angezeigten Kopplungen werden entfernt. Aufträge, die der Laptop schon erhalten hat, bleiben davon unberührt.",entries.associate{it.first to laptopOp("remove",id)})})
        }
        val setup=card("Windows verbinden")
        text(setup,"1   Routerprofil auf den Laptop übertragen und im Agenten speichern.\n2   QR-Code am Laptop scannen und die Geräte-ID vergleichen.")
        ui.add(setup,ui.button("Routerprofil"){routerProfile()})
        ui.add(setup,ui.button("Laptop scannen",true){
            startActivityForResult(Intent(this,QrScannerActivity::class.java).putExtra("pc",true),782)
        }.apply{isEnabled=supported.isNotEmpty()})
        text(setup,"Die Kopplung bleibt beim Wechsel von WLAN zu LAN erhalten. Für neue Tailscale-Einstellungen erneut scannen.")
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
            if(v.optJSONObject("Game")!=null)choices.add("Gaming-Modus" to {openGaming(d.optString("MAC"))})
            else choices.add("Gaming · 15 Min." to {legacyGaming(d)})
            val other=if(selected=="1")"2" else "1"
            action("Internet über Haus $other","route","Experiment für 15 Min. Nur öffentliche IPv4-Ziele. IPv6 und lokales DNS bleiben hier. Bei Abbruch gilt wieder der normale Anschluss. Bestehende Verbindungen können abbrechen.")
        }
        if(d.optBoolean("Paired")){
            action("Windows sperren","pc-lock","Der PC-Agent muss aktiv sein.")
            action("Windows herunterfahren","pc-shutdown","Nur bei lokaler Freigabe am PC. Ungespeicherte Arbeit vorher sichern.")
            action("Warteschlange leeren","pc-cancel","Bereits abgerufene Befehle können nicht zurückgenommen werden.")
            action("PC entkoppeln","pc-remove","Zugriff des PC-Agenten beenden.")
        }else choices.add("Windows koppeln (alter LAN-Agent)" to {pair(d)})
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
    private val targets=mutableMapOf<String,String>()
    private fun openGaming(mac:String?=null){
        if(mac!=null)targets[selected]=mac
        tab=5
        scroll.scrollTo(0,0)
        draw()
    }
    private fun gamePanel(v:JSONObject){
        ui.add(body,ui.button("Zurück zur Gerätekarte"){tab=0;scroll.scrollTo(0,0);draw()})
        val info=v.optJSONObject("Game")
        if(info==null){
            text(body,"Für die erweiterten Gaming-Funktionen Home Manager 0.9.2 auf beiden Routern installieren.",ui.warning)
            return
        }
        val active=info.optJSONObject("Active")
        if(active!=null){
            val live=card("Gaming · live",true)
            fun ms(key:String)=NetworkFormat.unit(active.optInt(key,-1),"ms")
            text(live,"Limit   ↓ "+active.optInt("Down")+"   ↑ "+active.optInt("Up")+" Mbit/s",ui.ink)
            text(live,"Aktuell   ↓ "+NetworkFormat.rate(active.optLong("LoadDown",-1))+"   ↑ "+NetworkFormat.rate(active.optLong("LoadUp",-1)))
            text(live,"Ping "+ms("Ping")+" · Ruhe "+ms("Idle")+" · Verlust "+NetworkFormat.unit(active.optInt("Loss",-1),"%"))
            val extra=active.optInt("Extra",-1)
            if(extra>=0)text(live,"Unter Last +$extra ms",if(extra>=30)ui.warning else ui.success)
            text(live,active.optString("State"),ui.ink)
            text(live,if(active.optBoolean("Adaptive"))"Dynamisch · passt sich je Richtung an" else "Feste Limits · nur Überwachung")
        }
        val profile=info.optJSONObject("Profile")
        val rows=v.rows("Devices")
        val saved=profile?.optString("MAC").orEmpty()
        if(profile!=null){
            val box=card("Gespeichertes Profil · Haus $selected")
            text(box,rows.firstOrNull{it.optString("MAC")==saved}?.let{labelFor(it)}?:saved,ui.ink)
            text(box,"↓ "+profile.optInt("Down")+"   ↑ "+profile.optInt("Up")+" Mbit/s · "+GameOptions.duration(profile.optInt("Minutes")))
            text(box,(if(profile.optBoolean("Adaptive"))"Dynamisch" else "Feste Limits")+" · Autostart "+(if(profile.optBoolean("Auto"))"an" else "aus"))
            if(info.optString("Status").isNotBlank())text(box,info.optString("Status"),ui.accent)
            if(profile.optBoolean("Auto"))button(box,"Autostart ausschalten","game-disarm","Das gespeicherte Profil bleibt erhalten. Eine laufende Sitzung kannst du separat beenden.")
        }
        if(v.optString("Mode").isNotEmpty())return
        val probe=info.optJSONObject("Probe")?:JSONObject()
        val running=probe.optBoolean("Running")
        val measured=GameOptions.fresh(probe.optLong("At"),System.currentTimeMillis()/1000)&&
            probe.optInt("LimitDown") in 2..2000&&probe.optInt("LimitUp") in 2..2000
        val test=card("Bandbreite · Haus $selected",true)
        when{
            running->text(test,"Kurztest läuft … Die Messung kann bis zu 45 Sekunden dauern.",ui.accent)
            probe.optString("Error").isNotBlank()->text(test,probe.optString("Error"),ui.warning)
            measured->{
                text(test,"Gemessen   ↓ "+probe.optInt("Down")+"   ↑ "+probe.optInt("Up")+" Mbit/s")
                text(test,"Vorschlag   ↓ "+probe.optInt("LimitDown")+"   ↑ "+probe.optInt("LimitUp")+" Mbit/s",ui.success)
                text(test,"85 % des niedrigeren Werts je Richtung. Der Vorschlag gilt 15 Minuten.")
            }
            else->text(test,"Kurztest starten oder deine stabilen Werte manuell eintragen. Das Ergebnis ist eine Schätzung.")
        }
        if(!running)button(test,if(measured)"Erneut messen" else "Bandbreite messen","game-probe","Der Router lädt 16 MiB von Cloudflare und sendet 4 MiB leere Testdaten. Das kann den Anschluss kurz auslasten. Es werden keine Limits gesetzt.")
        val c=card("Gerät priorisieren")
        val eligible=rows.filter{it.optString("IP").isNotBlank()&&!it.optBoolean("Blocked")&&!it.optString("IP").endsWith(".254")}
            .sortedByDescending{it.optBoolean("Active")}
        val target=targets[selected]?:saved
        val d=eligible.firstOrNull{it.optString("MAC")==target}
        if(d!=null)text(c,labelFor(d)+"\n"+d.optString("IP")+" · "+d.optString("MAC"),ui.ink)
        if(eligible.isEmpty()){text(c,"Kein geeignetes Gerät mit lokaler IP-Adresse.");return}
        ui.add(c,ui.button(if(d==null)"Gerät auswählen" else "Gerät wechseln"){
            AlertDialog.Builder(this).setTitle("Gaming-Gerät auswählen")
                .setItems(eligible.map{labelFor(it)+" · "+it.optString("IP")}.toTypedArray()){_,i->openGaming(eligible[i].optString("MAC"))}
                .setNegativeButton("Abbrechen",null).show()
        })
        if(!v.optBoolean("TC"))text(c,"Das Werkzeug tc wurde auf diesem Router nicht gefunden. Priorisierung ist damit nicht verfügbar.",ui.warning)
        if(d!=null&&!running){
            if(measured)ui.add(c,ui.button("Vorschlag übernehmen",true){gameEditor(d,profile,probe)})
            ui.add(c,ui.button("Limits und Autostart einstellen",!measured){gameEditor(d,profile,null)})
        }
        text(c,"Das Limit gilt für das ganze Haus. Nur der gewählte IPv4-Client erhält Vorrang. Pro Haus wird ein Profil gespeichert.")
    }
    private fun gameEditor(d:JSONObject,profile:JSONObject?,probe:JSONObject?){
        val h=selected
        val mac=d.optString("MAC")
        val existing=profile?.takeIf{it.optString("MAC")==mac}
        val panel=ui.column().apply{setPadding(ui.dp(22),ui.dp(8),ui.dp(22),ui.dp(8))}
        fun field(title:String,key:String)=EditText(this).apply{
            inputType=InputType.TYPE_CLASS_NUMBER
            hint=title
            val n=probe?.optInt("Limit"+key)?:profile?.optInt(key)
            if(n!=null&&n in 2..2000)setText(n.toString())
            panel.addView(TextView(this@NetworkActivity).apply{text=title})
            panel.addView(this)
        }
        val down=field("Download Mbit/s","Down")
        val up=field("Upload Mbit/s","Up")
        val duration=Spinner(this).apply{
            adapter=ArrayAdapter(this@NetworkActivity,android.R.layout.simple_spinner_dropdown_item,GameOptions.times.map{GameOptions.duration(it)})
            setSelection(GameOptions.times.indexOf(existing?.optInt("Minutes")?:15).coerceAtLeast(0))
            panel.addView(this)
        }
        fun flag(title:String,value:Boolean)=CheckBox(this).apply{text=title;isChecked=value;panel.addView(this)}
        val adaptive=flag("5G-Limits bei erhöhter Latenz anpassen",existing?.optBoolean("Adaptive")==true)
        val auto=flag("Bei erneuter Verbindung automatisch starten",existing?.optBoolean("Auto")==true&&d.optBoolean("Known"))
        auto.isEnabled=d.optBoolean("Known")
        if(!auto.isEnabled)panel.addView(TextView(this).apply{text="Für Autostart zuerst auf der Karte als bekannt markieren."})
        val dialog=AlertDialog.Builder(this).setTitle("Gaming · Haus $h").setMessage(labelFor(d)+" · Gesamtlimits von 2 bis 2000 Mbit/s")
            .setView(ScrollView(this).apply{addView(panel)})
            .setPositiveButton("Starten",null).setNeutralButton("Speichern",null).setNegativeButton("Abbrechen",null).create()
        dialog.show()
        fun submit(start:Boolean){
            val a=NetworkFormat.cap(down.text.toString())
            val b=NetworkFormat.cap(up.text.toString())
            if(a==null){down.error="2 bis 2000";return}
            if(b==null){up.error="2 bis 2000";return}
            if(h!=selected){dialog.dismiss();return}
            val minutes=GameOptions.times[duration.selectedItemPosition]
            val g=JSONObject().put("MAC",mac).put("Down",a).put("Up",b).put("Minutes",minutes)
                .put("Auto",auto.isChecked).put("Adaptive",adaptive.isChecked)
            val summary=buildString{
                append(labelFor(d)+" · "+GameOptions.duration(minutes)+"\n↓ $a   ↑ $b Mbit/s für das ganze Haus. Auch lokaler Verkehr kann betroffen sein.")
                if(adaptive.isChecked)append("\nDynamisch zwischen 50 und 100 % des Limits, mindestens 2 Mbit/s.")
                append("\nWährend der Sitzung wird der Ping zu 1.1.1.1 gemessen.")
                if(auto.isChecked)append("\nAutostart bei erneuter Erkennung dieser Netzwerkkarte. Das Gerät wird regelmäßig auf Erreichbarkeit geprüft.")
                if(profile!=null&&existing==null)append("\nDas bisherige Profil dieses Hauses wird ersetzt.")
                if(!start)append("\nDie Sitzung startet jetzt noch nicht.")
            }
            dialog.dismiss()
            confirm(if(start)"Speichern und starten" else "Profil speichern",summary,if(start)"game-start" else "game-profile",d,params=JSONObject().put("Game",g))
        }
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{submit(true)}
        dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setOnClickListener{submit(false)}
    }


    private fun legacyGaming(d:JSONObject){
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
