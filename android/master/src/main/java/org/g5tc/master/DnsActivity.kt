package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.widget.*
import org.g5tc.common.*
import org.json.JSONArray
import org.json.JSONObject
import java.text.NumberFormat
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors

/** A separate, non-exported screen. Query logs are fetched only on request,
 * never persisted, and never included in the normal router status polling. */
class DnsActivity:Activity(){
    private lateinit var ui:BlueUi
    private lateinit var connector:MasterAccess
    private lateinit var target:String
    private lateinit var status:TextView
    private lateinit var nav:LinearLayout
    private lateinit var body:LinearLayout
    private var preferred:MasterRoute?=null
    private var verified:MasterRoute?=null
    private var page=0
    private val views=listOf("stats","queries","filters","rules","info")
    private var snapshot:JSONObject?=null
    private var reading=false
    private var writing=false
    private var queued=false
    private var visible=false
    private var stale=false
    private var problem:String?=null
    private var notice:String?=null
    private var lastSuccess=0L
    private var search=""
    private var offset=0
    private var revision=0
    private val handler=Handler(Looper.getMainLooper())
    private val worker=Executors.newSingleThreadExecutor()
    private val controls=mutableListOf<Pair<Button,Boolean>>()
    private var statsLabels:Map<String,TextView> = emptyMap()
    private var lastRendered:String?=null
    private val periodic=object:Runnable{
        override fun run(){
            if(!visible)return
            if(page==0&&!reading&&!writing)refresh()
            handler.postDelayed(this,30000)
        }
    }
    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        val house=intent.getStringExtra("house")
        if(house !in listOf("1","2")){finish();return}
        target=house!!
        val source=Sites.all.firstOrNull{it.id==intent.getStringExtra("source")}
        val ts=intent.getStringExtra("tailnet")
        if(source!=null&&(ts==null||TailnetIPv4.valid(ts)))preferred=MasterRoute(source,ts)
        page=(savedInstanceState?.getInt("page")?:0).coerceIn(0,views.lastIndex)
        ui=BlueUi(this,dark);connector=MasterAccess(this,Vault(this))
        val root=ui.root()
        ui.add(root,ui.button("Zurück zu Master"){finish()},0)
        ui.add(root,ui.brand("BLUEIT / DNS CONTROL"),18)
        ui.add(root,ui.label("AdGuard Home",28f,bold=true),4)
        ui.add(root,ui.label("Haus "+target+" · "+Sites.all.first{it.id==target}.gateway,14f,ui.muted),3)
        nav=ui.column();ui.add(root,nav,18);renderNav()
        status=ui.label("Noch kein bestätigter DNS-Status",12f,ui.muted).apply{
            setLines(2);ellipsize=TextUtils.TruncateAt.END
            setOnClickListener{
                val message=listOfNotNull(problem,notice).joinToString("\n\n")
                if(message.isNotBlank())AlertDialog.Builder(this@DnsActivity).setTitle("AdGuard-Status").setMessage(message).setPositiveButton("Schließen",null).show()
            }
        }
        ui.add(root,status,8)
        body=ui.column();ui.add(root,body,8)
        render(force=true)
    }
    override fun onSaveInstanceState(outState:Bundle){
        outState.putInt("page",page)
        super.onSaveInstanceState(outState)
    }
    override fun onResume(){
        super.onResume()
        if(!::ui.isInitialized)return
        visible=true;refresh()
        handler.removeCallbacks(periodic);handler.postDelayed(periodic,30000)
    }
    override fun onPause(){visible=false;handler.removeCallbacks(periodic);super.onPause()}
    override fun onDestroy(){handler.removeCallbacksAndMessages(null);worker.shutdownNow();super.onDestroy()}
    private fun setText(v:TextView,text:String){if(v.text.toString()!=text)v.text=text}
    private fun renderNav(){
        nav.removeAllViews()
        nav.addView(ui.tabs(listOf("Statistik","Anfragen","Listen","Regeln","Info"),page){next->
            if(next!=page){
                page=next;revision++;snapshot=null;lastRendered=null;problem=null;notice=null;stale=false
                if(next==1)offset=0
                renderNav();render(force=true);refresh()
            }
        })
    }
    private fun button(parent:LinearLayout,label:String,primary:Boolean=false,danger:Boolean=false,mutation:Boolean=false,enabled:Boolean=true,run:()->Unit){
        val b=ui.button(label,primary,danger,run)
        if(mutation){controls.add(b to enabled);b.isEnabled=enabled&&!writing&&!stale&&verified!=null}
        else b.isEnabled=enabled
        ui.add(parent,b,8)
    }
    private fun updateStatus(){
        val time=if(lastSuccess>0)SimpleDateFormat("HH:mm:ss",Locale.getDefault()).format(Date(lastSuccess)) else ""
        val main=when{
            writing->"Änderung wird verarbeitet…"
            stale->"Letzter Stand "+time+" · nicht aktuell"
            reading->"Aktualisiere im Hintergrund…"
            time.isNotEmpty()->"Aktualisiert "+time
            else->"Noch kein bestätigter DNS-Status"
        }
        setText(status,main+"\n"+(problem?:notice?:if(verified?.remote==true)"Tailscale · verschlüsselt" else "Lokaler AdGuard-Zugang"))
        status.setTextColor(if(stale||problem!=null)ui.warning else ui.muted)
        controls.forEach{(b,enabled)->b.isEnabled=enabled&&!writing&&!stale&&verified!=null}
    }
    private fun render(force:Boolean=false){
        updateStatus()
        val key=if(page==0)"stats" else snapshot?.toString()?:"empty-"+page
        if(!force&&lastRendered==key){
            if(page==0)updateStats()
            return
        }
        lastRendered=key;controls.clear();statsLabels=emptyMap();body.removeAllViews()
        button(body,"Aktualisieren",true){refresh()}
        when(page){
            0->stats()
            1->queries()
            2->filters()
            3->rules()
            4->info()
        }
        updateStatus()
    }
    private fun stats(){
        val card=ui.card(highlight=true)
        ui.add(card,ui.brand("DNS / KONFIGURIERTER STATISTIKZEITRAUM"),0)
        val labels=linkedMapOf<String,TextView>()
        for((key,title)in listOf("Queries" to "DNS-Anfragen","Blocked" to "Durch Filter blockiert","Percent" to "Filter-Blockierungsquote","AverageMS" to "Ø Bearbeitungszeit")){
            val row=ui.column()
            val number=ui.label("–",26f,ui.accent,true)
            row.addView(number);ui.add(row,ui.label(title,13f,ui.muted),2)
            ui.add(card,row,14);labels[key]=number
        }
        ui.add(body,card,12)
        for((key,title)in listOf("TopBlocked" to "TOP BLOCKIERTE DOMAINS","TopQueried" to "TOP DNS-DOMAINS")){
            val c=ui.card()
            ui.add(c,ui.brand(title),0)
            val t=ui.label("–",14f,ui.ink)
            ui.add(c,t,12);labels[key]=t
            ui.add(body,c,12)
        }
        statsLabels=labels;updateStats()
        ui.add(body,ui.label("Die Zahlen betreffen Anfragen, die AdGuard auf diesem Router tatsächlich verarbeitet. Kein Maß für sämtliche Internetverbindungen.",12f,ui.muted),14)
    }
    private fun updateStats(){
        val s=snapshot?.optJSONObject("Stats")
        val n=NumberFormat.getIntegerInstance()
        fun value(key:String):String=if(s!=null&&s.has(key)&&!s.isNull(key))n.format(s.optLong(key)) else "–"
        val rate=if(s==null)null else DnsPolicy.blockedPercent(s.optLong("Queries"),s.optLong("Blocked"))
        val values=mapOf("Queries" to value("Queries"),"Blocked" to value("Blocked"),
            "Percent" to (rate?.let{String.format(Locale.getDefault(),"%.1f %%",it)}?:"–"),
            "AverageMS" to (s?.let{String.format(Locale.getDefault(),"%.2f ms",it.optDouble("AverageMS"))}?:"–"))
        for((k,v)in values)statsLabels[k]?.let{setText(it,v)}
        for(k in listOf("TopBlocked","TopQueried")){
            val a=s?.optJSONArray(k)
            val rows=if(a==null)emptyList() else (0 until a.length()).mapNotNull{a.optJSONObject(it)}
            val text=if(s==null)"–" else if(rows.isEmpty())"Keine Daten" else rows.joinToString("\n\n"){it.optString("Name")+" · "+n.format(it.optLong("Count"))}
            statsLabels[k]?.let{setText(it,text)}
        }
    }
    private fun queries(){
        ui.add(body,ui.label("DNS-Anfragen enthalten möglicherweise private Domains und Geräteadressen. Die App speichert diese Liste nicht dauerhaft.",12f,ui.muted),8)
        ui.add(body,ui.label(if(search.isEmpty())"Alle Anfragen" else "Suche: "+search,14f,bold=true),10)
        button(body,"Domain oder Client suchen"){
            val input=EditText(this).apply{setText(search);hint="example.org oder Client-IP";setSingleLine(true);filters=arrayOf(android.text.InputFilter.LengthFilter(253))}
            AlertDialog.Builder(this).setTitle("DNS-Anfragen suchen").setView(input)
                .setNegativeButton("Abbrechen",null).setPositiveButton("Suchen"){_,_->
                    search=input.text.toString().trim();offset=0;revision++;snapshot=null;render(force=true);refresh()
                }.show()
        }
        val data=snapshot?.optJSONArray("Queries")
        if(data==null){ui.add(body,ui.label("Keine bestätigten Daten geladen.",14f,ui.muted),10);return}
        ui.add(body,ui.label("Einträge "+(offset+1)+"–"+(offset+data.length()),13f,ui.muted),10)
        if(data.length()==0)ui.add(body,ui.label("Keine passenden DNS-Anfragen.",14f,ui.muted),8)
        for(i in 0 until data.length()){
            val d=data.optJSONObject(i)?:continue
            val domain=d.optString("Domain")
            val reason=d.optString("Reason")
            val c=ui.card()
            ui.add(c,ui.label(domain.ifBlank{"Unbekannte Domain"},16f,bold=true),0)
            ui.add(c,ui.label(DnsPolicy.reason(reason),13f,if(reason.startsWith("Filtered"))ui.warning else ui.muted,true),6)
            ui.add(c,ui.label(d.optString("Client")+" · "+d.optString("Type")+" · "+d.optString("Status"),12f,ui.muted),5)
            ui.add(c,ui.label(d.optString("Time"),12f,ui.muted),3)
            if(domain.isNotBlank())button(c,"Domainregel erstellen",mutation=true){
                AlertDialog.Builder(this).setTitle(domain)
                    .setItems(arrayOf("Domain sperren","Domain als Ausnahme erlauben")){_,which->
                        val allow=which==1
                        confirm(if(allow)"Ausnahme hinzufügen?" else "Domain sperren?",
                            domain+"\nDiese Regel gilt für die AdGuard-gefilterten DNS-Anfragen in Haus "+target+"."){
                            mutate(JSONObject().put("Action",if(allow)"domain-allow" else "domain-block").put("Domain",domain))
                        }
                    }.setNegativeButton("Abbrechen",null).show()
            }
            ui.add(body,c,10)
        }
        if(offset>0)button(body,"Neuere Anfragen"){offset=(offset-40).coerceAtLeast(0);revision++;snapshot=null;render(force=true);refresh()}
        if(snapshot?.optBoolean("HasMore")==true)button(body,"Ältere Anfragen"){offset+=40;revision++;snapshot=null;render(force=true);refresh()}
    }
    private fun filters(){
        val data=snapshot
        if(data==null){ui.add(body,ui.label("Filterstatus noch nicht bestätigt.",14f,ui.muted),10);return}
        val globally=data.optBoolean("FilteringEnabled")
        ui.add(body,ui.label(if(globally)"AdGuard-Filterung eingeschaltet" else "AdGuard-Filterung ausgeschaltet",15f,if(globally)ui.success else ui.warning,true),12)
        val catalog=data.optJSONArray("Catalog")
        button(body,"Aus Filterkatalog hinzufügen",primary=true,mutation=true,enabled=catalog!=null&&catalog.length()>0){
            val choices=(0 until (catalog?.length()?:0)).mapNotNull{catalog?.optJSONObject(it)}
            AlertDialog.Builder(this).setTitle("Geprüfter Filterkatalog")
                .setItems(choices.map{it.optString("Name")}.toTypedArray()){_,i->
                    val item=choices[i]
                    confirm("Filterliste hinzufügen?",item.optString("Name")+"\nÜberlappende HaGeZi-Listen nicht unnötig stapeln. Das Laden kann länger dauern."){
                        mutate(JSONObject().put("Action","filter-add").put("Catalog",item.optString("Key")))
                    }
                }.setNegativeButton("Abbrechen",null).show()
        }
        button(body,"Eigene Filter-URL hinzufügen",primary=true,mutation=true){customFilterDialog()}
        val list=data.optJSONArray("Filters")
        for(allow in listOf(false,true)){
            ui.add(body,ui.brand(if(allow)"AUSNAHMELISTEN" else "BLOCKLISTEN"),18)
            val rows=(0 until (list?.length()?:0)).mapNotNull{list?.optJSONObject(it)}.filter{it.optBoolean("Allowlist")==allow}
            if(rows.isEmpty())ui.add(body,ui.label("Keine Listen.",13f,ui.muted),6)
            for(d in rows){
                val id=d.optLong("ID")
                val active=d.optBoolean("Enabled")
                val name=d.optString("Name").ifBlank{"Filter "+id}
                val c=ui.card(highlight=active)
                ui.add(c,ui.label(name,17f,bold=true),0)
                ui.add(c,ui.label(if(active)"Aktiv" else "Deaktiviert",13f,if(active)ui.success else ui.muted,true),5)
                ui.add(c,ui.label(NumberFormat.getIntegerInstance().format(d.optLong("RulesCount"))+" Regeln",13f,ui.muted),4)
                ui.add(c,ui.label(d.optString("URL"),12f,ui.muted),4)
                val updated=d.optString("Updated")
                if(updated.isNotBlank())ui.add(c,ui.label("Aktualisiert: "+updated,12f,ui.muted),3)
                button(c,if(active)"Deaktivieren" else "Aktivieren",mutation=true){
                    confirm("Filterliste "+(if(active)"deaktivieren?" else "aktivieren?"),name+" · Haus "+target){
                        mutate(JSONObject().put("Action","filter-enable").put("FilterID",id).put("Allowlist",allow).put("Enabled",!active))
                    }
                }
                button(c,"Liste entfernen",danger=true,mutation=true){
                    confirm("Filterliste entfernen?",name+" wird aus der AdGuard-Konfiguration dieses Hauses entfernt."){
                        mutate(JSONObject().put("Action","filter-remove").put("FilterID",id).put("Allowlist",allow))
                    }
                }
                ui.add(body,c,10)
            }
            if(rows.isNotEmpty())button(body,if(allow)"Ausnahmelisten aktualisieren" else "Blocklisten aktualisieren",mutation=true){
                confirm("Filterlisten aktualisieren?","AdGuard entscheidet, welche Listen erneut heruntergeladen werden müssen."){
                    mutate(JSONObject().put("Action","filter-refresh").put("Allowlist",allow))
                }
            }
        }
    }
    private fun customFilterDialog(){
        val box=ui.column()
        val name=EditText(this).apply{
            hint="Name der Liste";setSingleLine(true);filters=arrayOf(android.text.InputFilter.LengthFilter(120))
        }
        val url=EditText(this).apply{
            hint="https://raw.githubusercontent.com/…"
            inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            setSingleLine(true);filters=arrayOf(android.text.InputFilter.LengthFilter(2048))
        }
        val allow=CheckBox(this).apply{text="Ausnahmeliste statt Blockliste"}
        ui.add(box,ui.label("Öffentliche GitHub-, GitLab-, Codeberg-Raw- oder jsDelivr-URL. GitHub-Dateilinks werden automatisch umgewandelt.",13f,ui.muted),4)
        ui.add(box,name,12);ui.add(box,url,10);ui.add(box,allow,8)
        box.setPadding(ui.dp(20),ui.dp(4),ui.dp(20),ui.dp(4))
        val d=AlertDialog.Builder(this).setTitle("Eigene Filterliste").setView(box)
            .setNegativeButton("Abbrechen",null).setPositiveButton("Weiter",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val n=name.text.toString().trim();val u=url.text.toString().trim()
            if(n.isBlank()){name.error="Name eingeben";return@setOnClickListener}
            if(!u.startsWith("https://")){url.error="Öffentliche HTTPS-URL eingeben";return@setOnClickListener}
            val isAllow=allow.isChecked
            d.dismiss()
            confirm("Filterliste hinzufügen?",n+"\n"+u+"\n"+(if(isAllow)"Ausnahmeliste" else "Blockliste")+" · Haus "+target){
                mutate(JSONObject().put("Action","filter-custom-add").put("FilterName",n).put("FilterURL",u).put("Allowlist",isAllow))
            }
        }}
        d.show()
    }
    private fun rules(){
        val data=snapshot
        val a=data?.optJSONArray("Rules")
        if(data==null||a==null||data.optString("Revision").isEmpty()){
            ui.add(body,ui.label("Regeln noch nicht bestätigt. Bitte zuerst aktualisieren.",14f,ui.muted),8);return
        }
        val old=(0 until a.length()).map{a.getString(it)}
        ui.add(body,ui.label(old.size.toString()+" eigene Regeln · Haus "+target,15f,bold=true),10)
        ui.add(body,ui.label("Eine Regel pro Zeile. Beispiel: ||example.org^ sperrt eine Domain; @@||example.org^ erlaubt sie als Ausnahme.",13f,ui.muted),6)
        button(body,"Eigene Regeln bearbeiten",primary=true,mutation=true){
            val input=EditText(this).apply{
                inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                typeface=android.graphics.Typeface.MONOSPACE;minLines=8;maxLines=16
                gravity=Gravity.TOP or Gravity.START
                setText(old.joinToString("\n"))
            }
            val dialog=AlertDialog.Builder(this).setTitle("Eigene DNS-Regeln").setView(input)
                .setNegativeButton("Abbrechen",null).setPositiveButton("Weiter",null).create()
            dialog.setOnShowListener{dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
                val next=DnsPolicy.splitRules(input.text.toString())
                if(!DnsPolicy.validRules(next)){input.error="Maximal 500 Regeln und 64 KiB; keine Zeile über 2048 Byte.";return@setOnClickListener}
                if(next==old){dialog.dismiss();return@setOnClickListener}
                dialog.dismiss()
                confirm("Regeln speichern?","Die vollständige Regelliste für Haus "+target+" wird ersetzt. Zwischenzeitliche Änderungen werden erkannt."){
                    mutate(JSONObject().put("Action","rules-save").put("Revision",data.optString("Revision")).put("Rules",JSONArray(next)))
                }
            }}
            dialog.show()
        }
        val c=ui.card()
        ui.add(c,ui.label(if(old.isEmpty())"Keine eigenen Regeln." else old.joinToString("\n"),13f,ui.ink).apply{typeface=android.graphics.Typeface.MONOSPACE},0)
        ui.add(body,c,12)
    }
    private fun info(){
        val d=snapshot?.optJSONObject("Info")
        val card=ui.card()
        ui.add(card,ui.brand("DNS-EINSTELLUNGEN / LESEN"),0)
        if(d==null)ui.add(card,ui.label("Noch keine bestätigten DNS-Einstellungen.",14f,ui.muted),10)
        else{
            val p=if(!d.has("ProtectionEnabled")||d.isNull("ProtectionEnabled"))"Unbekannt" else if(d.optBoolean("ProtectionEnabled"))"Aktiv" else "Deaktiviert"
            ui.add(card,ui.label("AdGuard-Schutz: "+p,16f,bold=true),10)
            ui.add(card,ui.label("Blockierungsmodus: "+d.optString("BlockingMode").ifBlank{"Unbekannt"},14f,ui.muted),8)
            val rate=if(!d.has("RateLimit")||d.isNull("RateLimit"))"Unbekannt" else d.optInt("RateLimit").toString()
            ui.add(card,ui.label("Rate-Limit: "+rate,14f,ui.muted),6)
        }
        ui.add(body,card,10)
        ui.add(body,ui.label("DNS-Upstream, Schutz-Gesamtschalter und DHCP bleiben in diesem Ausbau absichtlich unverändert.",12f,ui.muted),14)
    }
    private fun confirm(title:String,message:String,run:()->Unit){
        AlertDialog.Builder(this).setTitle(title).setMessage(message).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Bestätigen"){_,_->run()}.show()
    }
    private fun request(view:String,term:String,off:Int)=JSONObject().put("House",target).put("View",view).apply{
        if(view=="queries"){put("Search",term);put("Offset",off)}
    }
    private fun checkedRead(route:MasterRoute,q:JSONObject):JSONObject{
        val data=connector.connect(route).api.call("/v1/admin/dns/read",q)
        require(data.optString("House")==target&&data.optString("View")==q.optString("View")&&data.optBoolean("OK")){"DNS-Antwort nicht bestätigt"}
        return data
    }
    private fun refresh(){
        if(isDestroyed||!::ui.isInitialized)return
        if(reading||writing){queued=true;return}
        reading=true;updateStatus()
        val generation=revision
        val q=request(views[page],search,offset)
        val prior=verified?:preferred
        worker.execute{
            var data:JSONObject?=null
            var route:MasterRoute?=null
            var failure:String?=null
            try{
                val candidates=connector.routes(prior)
                val errors=mutableListOf<String>()
                for(candidate in candidates){
                    try{
                        data=checkedRead(candidate,q);route=candidate;break
                    }catch(e:Exception){
                        connector.invalidate()
                        // DNS read uses POST only to carry a bounded typed request.
                        // It is read-only and can be repeated after transient errors.
                        if(candidate.remote&&RefreshPolicy.retryRead(e)){
                            try{Thread.sleep(500);data=checkedRead(candidate,q);route=candidate;break}
                            catch(retry:Exception){connector.invalidate();errors.add(retry.message?:"Keine Verbindung")}
                        }else errors.add(e.message?:"Keine Verbindung")
                    }
                }
                if(data==null)failure=errors.distinct().joinToString("\n").ifBlank{"Kein erreichbarer Master-Zugang"}
            }catch(e:Exception){failure=e.message?:"DNS-Status nicht erreichbar"}
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                reading=false
                if(data!=null&&route!=null){verified=route;lastSuccess=System.currentTimeMillis()}
                if(generation==revision){
                    if(data!=null){snapshot=data;stale=false;problem=null}
                    else{stale=true;problem=failure}
                    render()
                }
                if(queued&&!writing){queued=false;refresh()}
            }
        }
    }
    private fun mutate(q:JSONObject){
        if(writing||isDestroyed)return
        val route=verified
        if(route==null||stale){Toast.makeText(this,"Zuerst den aktuellen Status prüfen.",Toast.LENGTH_SHORT).show();return}
        writing=true;notice=null;problem=null;updateStatus()
        q.put("House",target)
        worker.execute{
            var failure:String?=null
            try{
                // Exactly one explicit attempt. No retries or route failover
                // for writes, even after an ambiguous response.
                val result=connector.connect(route).api.call("/v1/admin/dns/write",q)
                require(result.optString("House")==target&&result.optBoolean("OK")){"Änderung nicht bestätigt"}
            }catch(e:Exception){connector.invalidate();failure=e.message?:"Antwort nicht bestätigt"}
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                writing=false;queued=false
                stale=true
                notice=if(failure==null)"Änderung bestätigt. Status wird neu gelesen." else null
                problem=failure?.let{"Änderung nicht sicher bestätigt: "+it+". Keine automatische Wiederholung."}
                // Keep the action feedback while reconciling actual state.
                if(failure!=null)notice=problem
                updateStatus();refresh()
            }
        }
    }
}
