package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.Gravity
import android.view.MotionEvent
import android.text.TextUtils
import android.util.Log
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.util.concurrent.Executors

/** Master controls are fixed API operations, not arbitrary shell commands. */
class MasterActivity:Activity(){
    private lateinit var vault:Vault
    private lateinit var ui:BlueUi
    private lateinit var nav:LinearLayout
    private lateinit var body:LinearLayout
    private lateinit var subtitle:TextView
    private lateinit var syncStatus:TextView
    private lateinit var connector:MasterAccess
    private var scroll:ScrollView?=null
    private val worker=Executors.newSingleThreadExecutor()
    private var site:Site?=null
    private var access:MasterRoute?=null
    private var fleet:Map<String,JSONObject> = emptyMap()
    private var error:String?=null
    // busy means a queued/running mutation, not a read.
    private var busy=false
    private var refreshing=false
    private var reload=false
    private var stale=false
    private var lastSuccess=0L
    private var failures=0
    private var notice:String?=null
    private var profileRevision=0
    private val aliases by lazy{getSharedPreferences("local_device_aliases",MODE_PRIVATE)}
    private var aliasRevision=0
    private var renderKey:List<Any?>?=null
    private var navPage=-1
    private var touching=false
    private var pendingRender=false
    private val writeControls=mutableListOf<Pair<Button,Boolean>>()
    private val dynamicLabels=mutableListOf<Pair<TextView,()->String>>()
    private var pairingSite:String?=null
    private var selected=0
    private val handler=Handler(Looper.getMainLooper())
    private var visible=false
    private val periodic=object:Runnable{
        override fun run(){
            if(!visible)return
            if(!busy&&!refreshing)load()
            handler.postDelayed(this,RefreshPolicy.pollDelay(access?.remote==true,failures))
        }
    }
    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        vault=Vault(this);ui=BlueUi(this,dark);connector=MasterAccess(this,vault)
        pairingSite=savedInstanceState?.getString("pairingSite")
        selected=(savedInstanceState?.getInt("page")?:if(intent.getBooleanExtra("showWol",false))5 else 0).coerceIn(0,5)
        val root=ui.root()
        scroll=root.parent as? ScrollView
        val header=LinearLayout(this).apply{orientation=LinearLayout.HORIZONTAL;gravity=Gravity.CENTER_VERTICAL}
        val heading=ui.column()
        heading.addView(ui.brand("BLUEIT / NETWORK CONTROL"))
        ui.add(heading,ui.label("G5TC Master",28f,bold=true),5)
        subtitle=ui.label("Lokaler Management-Zugang",13f,ui.muted)
        ui.add(heading,subtitle,3)
        header.addView(heading,LinearLayout.LayoutParams(0,-2,1f))
        header.addView(ui.button("Design"){Appearance.choose(this)},LinearLayout.LayoutParams(-2,-2))
        ui.add(root,header,0)
        nav=ui.column();ui.add(root,nav,22)
        syncStatus=ui.label("Verbindung wird geprüft…",12f,ui.muted).apply{
            setLines(2);ellipsize=TextUtils.TruncateAt.END
            setOnClickListener{val message=listOfNotNull(error,notice).joinToString("\n\n");if(message.isNotBlank())AlertDialog.Builder(this@MasterActivity).setTitle("Verbindungsstatus").setMessage(message).setPositiveButton("Schließen",null).show()}
        }
        ui.add(root,syncStatus,8)
        body=ui.column();ui.add(root,body,8)
        render(force=true)
        ui.add(root,ui.label("BlueIT · G5TC Master "+packageManager.getPackageInfo(packageName,0).versionName,12f,ui.muted),24)
    }
    override fun onSaveInstanceState(outState:Bundle){
        outState.putString("pairingSite",pairingSite);outState.putInt("page",selected)
        super.onSaveInstanceState(outState)
    }
    @Deprecated("Native Activity scanner callback")
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?){
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode!=PairingUi.REQUEST_CODE)return
        val target=Sites.all.firstOrNull{it.id==pairingSite}
        pairingSite=null
        val raw=PairingUi.result(requestCode,resultCode,data)?:return
        if(target!=null)PairingUi.accept(this,target,vault,raw){profileChanged()}
    }
    override fun onResume(){super.onResume();visible=true;load();handler.removeCallbacks(periodic);handler.postDelayed(periodic,RefreshPolicy.pollDelay(access?.remote==true,failures))}
    override fun onPause(){visible=false;handler.removeCallbacks(periodic);super.onPause()}
    override fun onDestroy(){handler.removeCallbacksAndMessages(null);worker.shutdownNow();super.onDestroy()}
    override fun dispatchTouchEvent(ev:MotionEvent):Boolean{
        if(ev.actionMasked==MotionEvent.ACTION_DOWN)touching=true
        val result=super.dispatchTouchEvent(ev)
        if(ev.actionMasked==MotionEvent.ACTION_UP||ev.actionMasked==MotionEvent.ACTION_CANCEL){
            touching=false
            if(pendingRender)handler.post{if(!isDestroyed&&!touching)render()}
        }
        return result
    }
    override fun onWindowFocusChanged(hasFocus:Boolean){
        super.onWindowFocusChanged(hasFocus)
        if(hasFocus&&pendingRender&&::body.isInitialized&&!isDestroyed)render()
    }
    private fun adminKey(s:Site){
        val input=EditText(this).apply{hint="64 Hex-Zeichen";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD}
        val dialog=AlertDialog.Builder(this).setTitle("Admin-Schlüssel · Haus "+s.id)
            .setMessage("Vom eigenen Router-Terminal beziehen. Niemals an Companion-Nutzer weitergeben.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        dialog.setOnShowListener{dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            try{vault.putSecret("admin_"+s.id,Hex.token(input.text.toString()));dialog.dismiss();profileChanged()}
            catch(e:Exception){input.error=e.message?:"Ungültiger Schlüssel"}
        }}
        dialog.show()
    }
    private fun hasAdmin(s:Site)=try{vault.getSecret("admin_"+s.id)!=null}catch(_:Exception){false}
    private fun profileChanged(){profileRevision++;render();load()}
    private fun go(page:Int){if(selected==page)return;selected=page;render(force=true,resetScroll=true)}
    private fun section(s:String){ui.add(body,ui.brand(s),12)}
    private fun online(house:String)=fleet[house]?.optBoolean("Online")==true
    private fun statusLabel(state:String)=when(state){
        "active"->"Schutz aktiv";"paused"->"Werbepause";"fallback"->"DNS-Ersatzbetrieb"
        "pending"->"Ausstehend";"off"->"Deaktiviert";else->"Unbekannt"
    }
    private fun action(house:String,action:String,ip:String="",mac:String="",id:String="",seconds:Int=0,confirm:Boolean=false,name:String=""){
        val q=JSONObject().put("House",house).put("Action",action).put("IP",ip).put("MAC",mac)
            .put("ID",id).put("Seconds",seconds).put("Confirm",confirm)
        if(name.isNotEmpty())q.put("Name",name)
        load(q)
    }
    private fun trackWrite(button:Button,enabled:Boolean=true):Button{
        writeControls.add(button to enabled)
        button.isEnabled=enabled&&!busy
        return button
    }
    private fun addButton(parent:LinearLayout,label:String,primary:Boolean=false,danger:Boolean=false,enabled:Boolean=true,mutating:Boolean=false,click:()->Unit){
        val button=ui.button(label,primary,danger,click)
        if(mutating)trackWrite(button,enabled) else button.isEnabled=enabled
        ui.add(parent,button,8)
    }
    private fun updateWriteControls(){
        for((button,enabled)in writeControls){
            val next=enabled&&!busy
            if(button.isEnabled!=next)button.isEnabled=next
        }
    }
    private fun setText(view:TextView,value:String){if(view.text.toString()!=value)view.text=value}
    private fun dynamic(parent:LinearLayout,size:Float,color:Int=ui.muted,bold:Boolean=false,top:Int=4,value:()->String){
        val label=ui.label(value(),size,color,bold)
        dynamicLabels.add(label to value)
        ui.add(parent,label,top)
    }
    private fun updateStatus(){
        val local=site
        setText(subtitle,when{
            access?.remote==true->"Tailscale · Haus "+local?.id+" · "+access?.tailnet
            local!=null->"Lokaler Zugang · Haus "+local.id+" · "+local.gateway
            else->"Kein verifizierter Router-Zugang"
        })
        val time=if(lastSuccess>0)SimpleDateFormat("HH:mm:ss",Locale.getDefault()).format(Date(lastSuccess)) else null
        val first=when{
            busy->"Änderung wird verarbeitet…"
            stale->"Letzter Stand "+(time?:"unbekannt")+" · nicht aktuell"
            refreshing->"Aktualisiere im Hintergrund…"
            time!=null->"Aktualisiert "+time
            else->"Noch kein bestätigter Status"
        }
        val second=error?:notice?:if(stale&&refreshing)"Erneuter Verbindungsversuch…" else if(access?.remote==true)"Privater VPN-Zugang" else "Lokale Verwaltung"
        setText(syncStatus,first+"\n"+second)
        syncStatus.setTextColor(if(stale||error!=null)ui.warning else ui.muted)
    }
    private fun confirm(title:String,message:String,run:()->Unit){
        AlertDialog.Builder(this).setTitle(title).setMessage(message).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Bestätigen"){_,_->run()}.show()
    }
    private fun ipDialog(house:String,title:String,done:(String)->Unit){
        val site=Sites.all.first{it.id==house}
        val fields=ui.column()
        val ip=EditText(this).apply{hint=site.prefix+"100";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS}
        fields.addView(ip)
        val d=AlertDialog.Builder(this).setTitle(title).setView(fields).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val value=ip.text.toString().trim()
            val tail=value.removePrefix(site.prefix)
            val n=tail.toIntOrNull()
            if(!value.startsWith(site.prefix)||n==null||n !in 2..254||value!=site.prefix+n){
                ip.error="Nur lokale Host-IP in Haus "+house;return@setOnClickListener
            }
            d.dismiss();done(value)
        }}
        d.show()
    }
    private fun manualMacDialog(house:String,ip:String){
        val mac=EditText(this).apply{
            hint="MAC-Adresse"
            inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        }
        val d=AlertDialog.Builder(this).setTitle("IPv6-MAC zuordnen")
            .setMessage("Haus $house · $ip\nDie MAC-Adresse muss zum aktuellen DHCP-Eintrag dieses Geräts gehören.")
            .setView(mac).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val address=ManualDnsPolicy.normalizeMac(mac.text.toString())
            if(address==null){
                mac.error="Gültige Geräte-MAC eingeben, z. B. 02:11:22:33:44:55"
                return@setOnClickListener
            }
            // The fleet may have refreshed while this dialog was open.
            val list=fleet[house]?.optJSONArray("Manual")
            val registered=list?.let{a->List(a.length()){a.optString(it)}}
            if(!ManualDnsPolicy.canBind(ip,registered,online(house),stale)){
                d.dismiss()
                Toast.makeText(this,"Gerät nicht bestätigt. Geräte aktualisieren und IPv4-Eintrag prüfen.",Toast.LENGTH_LONG).show()
                return@setOnClickListener
            }
            d.dismiss()
            action(house,"manual-bind-mac",ip=ip,mac=address)
        }}
        d.show()
    }
    // Build a structural key from the data actually shown on this tab.
    // Raw LastSeen timestamps, pause seconds, RAM and uptime are volatile;
    // those labels update in place. Stable polls never recreate buttons.
    private fun pageKey():List<Any?> = buildList {
        add(selected)
        add(aliasRevision)
        when(selected){
            0->for(s in Sites.all){
                val r=fleet[s.id];val n=r?.optJSONObject("S2S")
                add(listOf(s.id,r?.optBoolean("Online"),r?.optBoolean("Healthy"),
                    r?.optString("PeerState"),r?.optString("Error"),
                    n?.optBoolean("Installed"),n?.optBoolean("Active")))
            }
            1->{
                for((id,where,entry)in placements()){
                    val d=entry.row
                    add(RefreshPolicy.deviceKey(id,where,entry.house,d.optString("MAC"),
                        d.optString("IP"),d.optString("State"),d.optBoolean("Present")))
                    add(d.optString("Hostname"))
                }
                for(s in Sites.all)add(listOf(s.id,online(s.id),fleet[s.id]?.optJSONArray("Manual")?.toString()))
            }
            2->for(s in Sites.all)add(listOf(s.id,online(s.id),fleet[s.id]?.optJSONObject("S2S")?.toString()))
            4->{add(access);for(s in Sites.all)add(listOf(s.id,online(s.id),fleet[s.id]?.optJSONObject("TailDNS")?.toString()))}
            5->for(s in Sites.all)add(listOf(s.id,online(s.id),fleet[s.id]?.optJSONObject("WOL")?.toString()))
            3->{
                add(profileRevision);add(site?.id)
                for(s in Sites.all){
                    val r=fleet[s.id]
                    add(listOf(s.id,online(s.id),r?.optString("TailscaleIP"),r?.optString("RemoteAdmin"),
                        vault.remoteAddress(s),vault.fingerprint(s)))
                }
            }
        }
    }
    private fun render(force:Boolean=false,resetScroll:Boolean=false){
        updateStatus()
        updateWriteControls()
        val key=pageKey()
        if(!force&&renderKey==key){
            pendingRender=false
            for((label,value)in dynamicLabels)setText(label,value())
            return
        }
        if(!force&&(touching||!hasWindowFocus())){pendingRender=true;return}
        pendingRender=false
        renderKey=key
        val oldScroll=if(resetScroll)0 else scroll?.scrollY?:0
        if(navPage!=selected){
            navPage=selected
            nav.removeAllViews()
            nav.addView(ui.tabs(listOf("Start","Geräte","Netz","Router","DNS","WOL"),selected){go(it)})
        }
        writeControls.clear();dynamicLabels.clear()
        body.removeAllViews()
        when(selected){
            0->overview()
            1->devices()
            2->network()
            3->routers()
            4->dnsPage()
            5->wolPage()
        }
        scroll?.post{if(!isDestroyed&&!touching)scroll?.scrollTo(0,oldScroll)}
    }
    private fun companionId(house:String,mac:String):String?{
        val rows=fleet[house]?.optJSONArray("Devices")?:return null
        for(i in 0 until rows.length()){
            val d=rows.optJSONObject(i)?:continue
            if(d.optString("MAC").equals(mac,true))return d.optString("ID").takeIf{it.isNotBlank()}
        }
        return null
    }
    private fun macAliasKey(house:String,mac:String)="mac:"+house+":"+mac.lowercase(Locale.ROOT)
    private fun aliasKey(house:String,mac:String,id:String?=null):String{
        val identity=id?.takeIf{it.isNotBlank()}?:companionId(house,mac)
        return if(identity!=null)"device:"+identity else macAliasKey(house,mac)
    }
    private fun localAlias(house:String,mac:String,id:String?=null):String{
        return aliases.getString(aliasKey(house,mac,id),"").orEmpty()
    }
    private fun displayName(house:String,row:JSONObject,id:String?=null):String{
        val mac=row.optString("MAC")
        return localAlias(house,mac,id).ifBlank{row.optString("Hostname").ifBlank{row.optString("Name").ifBlank{mac}}}
    }
    private fun deviceDetails(row:JSONObject):String{
        return listOf(row.optString("Hostname"),row.optString("IP"),row.optString("MAC")).filter{it.isNotBlank()}.distinct().joinToString(" · ")
    }
    private fun aliasDialog(house:String,row:JSONObject,id:String?=null){
        val mac=row.optString("MAC");if(mac.isBlank())return
        val input=EditText(this).apply{hint="Eigener Name (leer = automatisch)";setText(localAlias(house,mac,id))}
        val d=AlertDialog.Builder(this).setTitle("Lokaler Gerätename").setMessage("Nur auf diesem Handy gespeichert. Der DHCP-Hostname bleibt unverändert.").setView(input)
            .setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val value=input.text.toString().trim()
            if(value.codePointCount(0,value.length)>64||value.any{Character.isISOControl(it)}){input.error="Maximal 64 Zeichen ohne Steuerzeichen";return@setOnClickListener}
            val edit=aliases.edit()
            val key=aliasKey(house,mac,id)
            if(value.isBlank())edit.remove(key)
            else edit.putString(key,value)
            edit.apply();aliasRevision++;d.dismiss();render(force=true)
        }}
        d.show()
    }
    private fun wolDialog(house:String,initialMac:String="",initialName:String=""){
        val fields=ui.column()
        val name=EditText(this).apply{hint="Gerätename";setText(initialName)}
        val mac=EditText(this).apply{hint="00:11:22:33:44:55";setText(initialMac);inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS}
        fields.addView(name);fields.addView(mac)
        val d=AlertDialog.Builder(this).setTitle("WOL-Gerät · Haus "+house).setView(fields).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val n=name.text.toString().trim();val m=mac.text.toString().trim().lowercase()
            if(n.isBlank()||n.codePointCount(0,n.length)>64){name.error="1–64 Zeichen";return@setOnClickListener}
            if(!m.matches(Regex("([0-9a-f]{2}:){5}[0-9a-f]{2}"))){mac.error="Ungültige MAC-Adresse";return@setOnClickListener}
            d.dismiss();action(house,"wol-add",mac=m,name=n)
        }}
        d.show()
    }
    private fun wolPage(){
        section("WAKE-ON-LAN")
        ui.add(body,ui.label("Geräte im jeweiligen Heimnetz aufwecken. Ein gesendetes Magic Packet bestätigt keinen erfolgreichen Start.",13f,ui.muted),5)
        addButton(body,"Geräteliste aktualisieren",true){load()}
        for(s in Sites.all){
            val w=fleet[s.id]?.optJSONObject("WOL");val c=ui.card(highlight=online(s.id))
            ui.add(c,ui.label("Haus "+s.id,20f,bold=true),0)
            if(!online(s.id)||w==null){
                ui.add(c,ui.label("Router offline oder WOL-Update erforderlich.",13f,ui.muted),5)
            }else if(w.optString("Error").isNotBlank()){
                ui.add(c,ui.label(w.optString("Error"),13f,ui.warning),5)
            }else{
                addButton(c,"Gerät manuell hinzufügen",true,mutating=true){wolDialog(s.id)}
                val devices=w.optJSONArray("Devices")
                for(i in 0 until (devices?.length()?:0)){
                    val row=devices!!.getJSONObject(i);val mac=row.getString("MAC");val name=displayName(s.id,row)
                    ui.add(c,ui.label(name,16f,bold=true),12)
                    ui.add(c,ui.label(deviceDetails(row),12f,ui.muted),3)
                    addButton(c,"Lokalen Namen ändern"){aliasDialog(s.id,row)}
                    addButton(c,"Aufwecken",true,mutating=true){confirm("Gerät aufwecken?",name+" · Haus "+s.id){action(s.id,"wol-wake",mac=mac,confirm=true)}}
                    addButton(c,"Eintrag entfernen",danger=true,mutating=true){confirm("WOL-Eintrag entfernen?",name){action(s.id,"wol-remove",mac=mac)}}
                }
                val candidates=w.optJSONArray("Candidates")
                if((candidates?.length()?:0)>0)addButton(c,"Aus DHCP-Geräten auswählen",mutating=true){
                    val a=candidates!!
                    val labels=Array(a.length()){i->val r=a.getJSONObject(i);displayName(s.id,r)+" · "+r.optString("IP")}
                    AlertDialog.Builder(this).setTitle("WOL-Fähigkeit am Gerät prüfen").setItems(labels){_,i->val r=a.getJSONObject(i);wolDialog(s.id,r.getString("MAC"),r.optString("Hostname").ifBlank{r.getString("MAC")})}.setNegativeButton("Abbrechen",null).show()
                }
            }
            ui.add(body,c)
        }
    }
    private fun tailDNSDialog(house:String){
        val input=EditText(this).apply{hint="100.x.x.x";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS}
        val d=AlertDialog.Builder(this).setTitle("Tailscale-DNS freigeben · Haus "+house)
            .setMessage("Nur die Tailscale-IPv4 eines eigenen autorisierten Geräts. DNS-Einstellungen im Tailnet werden nicht verändert.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Freigeben",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val value=input.text.toString().trim()
            if(!TailnetIPv4.valid(value)){input.error="Gültige Tailscale-IPv4 erforderlich";return@setOnClickListener}
            d.dismiss();action(house,"taildns-add",ip=value,confirm=true)
        }}
        d.show()
    }
    private fun tailDNSCard(house:String,c:LinearLayout){
        val t=fleet[house]?.optJSONObject("TailDNS")?:return
        ui.add(c,ui.brand("TAILSCALE / DNS-FERNSCHUTZ"),14)
        val state=t.optString("State")
        val label=when(state){
            "ready"->"Router-DNS bereit · Client-Test erforderlich"
            "disabled"->"Deaktiviert"
            "dns_unhealthy"->"AdGuard nicht erreichbar"
            "pending"->"Prüfung ausstehend"
            else->"Firewall nicht bestätigt"
        }
        ui.add(c,ui.label(label,14f,if(state=="ready")ui.success else ui.muted),4)
        ui.add(c,ui.label(t.optString("Address")+" · TCP/UDP 53",13f,ui.muted),4)
        addButton(c,"Tailscale-Gerät freigeben",mutating=true,enabled=online(house)&&access!=null){tailDNSDialog(house)}
        val allowed=t.optJSONArray("Allowed")
        for(i in 0 until (allowed?.length()?:0)){
            val ip=allowed!!.getString(i)
            ui.add(c,ui.label(ip,13f),7)
            addButton(c,"DNS-Freigabe entfernen",danger=true,mutating=true){confirm("DNS-Freigabe entziehen?","Gerät muss vorher einen anderen DNS-Server verwenden können."){action(house,"taildns-remove",ip=ip,confirm=true)}}
        }
        ui.add(c,ui.label("Tailscale-DNS erst nach Tests im Admin-Portal einstellen. Geräte ohne Freigabe dürfen diesen Server nicht als globalen DNS verwenden.",12f,ui.muted),8)
    }
    private fun dnsPage(){
        section("DNS / ADGUARD HOME")
        ui.add(body,ui.label("Statistiken, DNS-Anfragen, Filterlisten und eigene Regeln für den ausgewählten Router.",14f,ui.muted),5)
        for(s in Sites.all){
            val c=ui.card(highlight=online(s.id))
            ui.add(c,ui.label("Haus "+s.id,20f,bold=true),0)
            ui.add(c,ui.label(if(online(s.id))"Router erreichbar" else "Router derzeit nicht bestätigt",13f,if(online(s.id))ui.success else ui.muted),4)
            addButton(c,"AdGuard verwalten",true,enabled=online(s.id)&&access!=null){openDns(s.id)}
            if(online(s.id))tailDNSCard(s.id,c)
            ui.add(body,c)
        }
        addButton(body,"Router-Status aktualisieren"){load()}
        ui.add(body,ui.label("Die Regeln wirken auf die vom jeweiligen Router über AdGuard gefilterten DNS-Anfragen. Andere Geräte werden nicht automatisch registriert.",12f,ui.muted),12)
    }
    private fun openDns(house:String){
        val route=access?:return
        startActivity(Intent(this,DnsActivity::class.java).putExtra("house",house)
            .putExtra("source",route.site.id).putExtra("tailnet",route.tailnet))
    }
    private fun overview(){
        section("SYSTEMSTATUS / BEIDE STANDORTE")
        val card=ui.card(highlight=true)
        ui.add(card,ui.label(fleet.values.count{it.optBoolean("Online")}.toString()+" / 2 Router erreichbar",24f,ui.accent,true),0)
        ui.add(card,ui.label("Verifizierte Management-Verbindungen. Ein pausierter Site-to-Site-Tunnel ist separat davon.",13f,ui.muted),6)
        addButton(card,"Status aktualisieren",true){load()}
        addButton(card,"Netzwerkzentrale",true){startActivity(Intent(this,NetworkActivity::class.java))}
        addButton(card,"Updates und Automatisierungen"){startActivity(Intent(this,OpsActivity::class.java))}
        ui.add(body,card)
        Sites.all.forEach{s->
            val row=fleet[s.id];val connected=online(s.id)
            val c=ui.card(highlight=connected)
            ui.add(c,ui.label("Haus "+s.id,20f,bold=true),0)
            ui.add(c,ui.label(s.gateway+" · "+if(connected)"Erreichbar" else "Nicht verifiziert",13f,if(connected)ui.success else ui.muted),4)
            if(connected&&row!=null){
                ui.add(c,ui.label("DNS: "+if(row.optBoolean("Healthy"))"bereit" else "Ersatzbetrieb",14f,ui.muted),7)
                val network=row.optJSONObject("S2S")
                val s2s=if(network?.optBoolean("Installed")==true)if(network.optBoolean("Active"))"aktiv" else "pausiert" else "nicht verfügbar"
                ui.add(c,ui.label("Site-to-Site: "+s2s,14f,ui.muted),3)
                val peer=when(row.optString("PeerState")){"connected"->"verbunden";"offline"->"offline";else->"nicht gekoppelt"}
                ui.add(c,ui.label("Router-Abgleich: "+peer,14f,ui.muted),3)
                addButton(c,"Netz verwalten"){go(2)}
                addButton(c,"AdGuard verwalten"){openDns(s.id)}
            }else ui.add(c,ui.label(row?.optString("Error")?.takeIf{it.isNotBlank()}?:"Router-Profil einrichten",13f,ui.muted),8)
            ui.add(body,c)
        }
    }
    private data class Seen(val house:String,val row:JSONObject)
    private fun placements():List<Triple<String,String?,Seen>>{
        val groups=linkedMapOf<String,MutableList<Seen>>()
        for((house,r)in fleet)if(r.optBoolean("Online")){
            val entries=r.optJSONArray("Devices")?:continue
            for(i in 0 until entries.length()){
                val d=entries.optJSONObject(i)?:continue
                val id=d.optString("ID")
                if(id.isBlank())continue
                groups.getOrPut(id){mutableListOf()}.add(Seen(house,d))
            }
        }
        return groups.toSortedMap().map{(id,records)->
            val chosen=DevicePlacement.choose(records.map{Observation(it.house,it.row.optLong("LastSeen"),it.row.optBoolean("Present"))})
            val target=records.firstOrNull{it.house==chosen}?:records.first()
            Triple(id,chosen,target)
        }
    }
    private fun latestDevice(house:String,id:String):JSONObject?{
        val rows=fleet[house]?.optJSONArray("Devices")?:return null
        for(i in 0 until rows.length()){
            val row=rows.optJSONObject(i)?:continue
            if(row.optString("ID")==id)return row
        }
        return null
    }
    private fun devices(){
        section("HOME PROTECT / GEMEINSAME GERÄTE")
        addButton(body,"Geräte aktualisieren",true){load()}
        val placements=placements()
        for(house in listOf("1","2","unknown")){
            section(if(house=="unknown")"STANDORT NICHT BESTÄTIGT" else "HAUS "+house)
            val matching=placements.filter{(it.second?:"unknown")==house}
            if(matching.isEmpty())ui.add(body,ui.label("Keine zuletzt hier erkannten Companion-Geräte.",13f,ui.muted),4)
            for((id,where,entry)in matching){
                val d=entry.row;val state=d.optString("State")
                val c=ui.card(highlight=d.optBoolean("Present")&&where!=null)
                ui.add(c,ui.label(displayName(entry.house,d,id),17f,bold=true),0)
                ui.add(c,ui.label(deviceDetails(d),13f,ui.muted),4)
                addButton(c,"Lokalen Namen ändern"){aliasDialog(entry.house,d,id)}
                val location=if(where==null)"Standort nicht bestätigt" else if(d.optBoolean("Present"))"Kürzlich in Haus "+where+" erkannt" else "Zuletzt in Haus "+where+" gesehen"
                ui.add(c,ui.label(location,13f,ui.muted),4)
                dynamic(c,14f,if(state=="active")ui.success else ui.warning,true,8){
                    val latest=latestDevice(entry.house,id)?:d
                    val current=latest.optString("State")
                    statusLabel(current)+(if(current=="paused")" · "+latest.optInt("Remaining")+" s" else "")
                }
                if(state=="paused")addButton(c,"Schutz fortsetzen",true,mutating=true){action(entry.house,"device-resume",id=id)}
                else addButton(c,"60 Sekunden pausieren",true,mutating=true){action(entry.house,"device-pause",id=id,seconds=60)}
                addButton(c,"Registrierung entfernen",danger=true,mutating=true){
                    confirm("Gerät abmelden?","Bei verbundenen Routern wird die gemeinsame Registrierung entfernt."){action(entry.house,"device-remove",id=id)}
                }
                ui.add(body,c)
            }
        }
        section("MANUELLE DNS-GERÄTE / PRO ROUTER")
        for(s in Sites.all){
            val r=fleet[s.id];val connected=online(s.id)
            val c=ui.card()
            ui.add(c,ui.label("Haus "+s.id,18f,bold=true),0)
            val manual=r?.optJSONArray("Manual")
            if(!connected)ui.add(c,ui.label("Router nicht erreichbar",13f,ui.muted))
            else{
                addButton(c,"IPv4-Gerät hinzufügen",true,mutating=true){
                    ipDialog(s.id,"Manuelles Adblock-Gerät"){ip->action(s.id,"manual-add",ip=ip)}
                }
                if(manual==null||manual.length()==0){
                    ui.add(c,ui.label("Für IPv6 zuerst das IPv4-Gerät hinzufügen. Danach kannst du dem Eintrag die MAC-Adresse zuordnen.",13f,ui.muted),8)
                }else for(i in 0 until manual.length()){
                    val ip=manual.getString(i)
                    ui.add(c,ui.label(ip,15f,bold=true),14)
                    addButton(c,"IPv6-MAC zuordnen",mutating=true){manualMacDialog(s.id,ip)}
                    addButton(c,"Pausieren · 1 Minute",mutating=true){action(s.id,"manual-pause",ip=ip,seconds=60)}
                    addButton(c,"Schutz fortsetzen",mutating=true){action(s.id,"manual-resume",ip=ip)}
                    addButton(c,"Entfernen",danger=true,mutating=true){confirm("Manuellen Eintrag entfernen?",ip){action(s.id,"manual-remove",ip=ip)}}
                }
            }
            ui.add(body,c)
        }
        ui.add(body,ui.label("Standorte werden anhand letzter verifizierter LAN-Kontakte angezeigt, nicht anhand einer bloßen DHCP-Reservierung.",12f,ui.muted),16)
    }
    private fun network(){
        section("SITE-TO-SITE / FIREWALL")
        addButton(body,"Netzstatus aktualisieren",true){load()}
        val bothReady=Sites.all.all{s->
            val v=fleet[s.id]?.optJSONObject("S2S")
            online(s.id)&&v?.optBoolean("Installed")==true&&v.optString("Hooks")=="first"
        }
        for(s in Sites.all){
            val r=fleet[s.id];val v=r?.optJSONObject("S2S")
            val c=ui.card(highlight=online(s.id))
            ui.add(c,ui.label("Haus "+s.id,20f,bold=true),0)
            if(!online(s.id)||v?.optBoolean("Installed")!=true){
                ui.add(c,ui.label(v?.optString("Error")?.takeIf{it.isNotBlank()}?:"Site-to-Site noch nicht verfügbar",13f,ui.muted),8)
            }else{
                val active=v.optBoolean("Active")
                ui.add(c,ui.label(if(active)"Weiterleitung freigegeben" else "Pausiert",16f,if(active)ui.success else ui.warning,true),8)
                ui.add(c,ui.label("Route zum Partner: "+if(v.optBoolean("RemoteRoute"))"vorhanden" else "fehlt",13f,ui.muted),4)
                ui.add(c,ui.label("Firewall-Hooks: "+v.optString("Hooks")+" · Persistenz: "+if(v.optBoolean("Persistent"))"eingerichtet" else "nicht bestätigt",12f,ui.muted),4)
                if(active)addButton(c,"Site-to-Site pausieren",danger=true,mutating=true){
                    confirm("Verbindung pausieren?","Nur die standortübergreifende Weiterleitung dieses Routers wird pausiert."){action(s.id,"s2s-pause")}
                }
                else addButton(c,"Site-to-Site aktivieren",true,enabled=bothReady,mutating=true){
                    confirm("Site-to-Site für Haus "+s.id+" aktivieren?",
                        "Prüfe vorher die Ausschlusslisten beider Häuser. Die Tailscale-Subnetzrouten müssen separat genehmigt werden. Nicht ausgeschlossene Geräte können nach der vollständigen Einrichtung standortübergreifend kommunizieren."){
                        action(s.id,"s2s-enable",confirm=true)
                    }
                }
                ui.add(c,ui.brand("BLACKLIST · BEIDE RICHTUNGEN"),16)
                val list=v.optJSONArray("Blocked")
                if(list==null||list.length()==0)ui.add(c,ui.label("Keine IP-Ausschlüsse eingetragen.",13f,ui.warning),5)
                else for(i in 0 until list.length()){
                    val ip=list.getString(i)
                    val line=LinearLayout(this).apply{orientation=LinearLayout.HORIZONTAL;gravity=Gravity.CENTER_VERTICAL}
                    line.addView(ui.label(ip,14f),LinearLayout.LayoutParams(0,-2,1f))
                    line.addView(trackWrite(ui.button("Entfernen",danger=true){
                        confirm("IP-Ausschluss entfernen?","Das Gerät "+ip+" kann bei aktivem Site-to-Site wieder erreichbar werden."){action(s.id,"s2s-remove",ip=ip)}
                    }))
                    ui.add(c,line,6)
                }
                addButton(c,"Lokale IP ausschließen",true,mutating=true){
                    ipDialog(s.id,"Site-to-Site-Ausschluss"){ip->action(s.id,"s2s-add",ip=ip)}
                }
            }
            ui.add(body,c)
        }
        ui.add(body,ui.label("Blacklist und Werbefilter sind unabhängig. IPv4-Site-to-Site; keine automatische Aktivierung und keine Änderung der WAN- oder Mesh-Konfiguration.",12f,ui.muted),14)
    }
    private fun remoteAddressDialog(s:Site){
        val input=EditText(this).apply{
            hint="Tailscale-IPv4 des Routers"
            setText(vault.remoteAddress(s).orEmpty())
            inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        }
        val d=AlertDialog.Builder(this).setTitle("Tailscale-Zugang · Haus "+s.id)
            .setMessage("Über SSH verifizierte Tailscale-IP des Routers. Leeres Feld entfernt dieses Fernzugriffsprofil. Zertifikat und Admin-Schlüssel bleiben erhalten.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            try{vault.setRemoteAddress(s,input.text.toString());d.dismiss();profileChanged()}
            catch(e:Exception){input.error=e.message?:"Ungültige Tailscale-IP"}
        }}
        d.show()
    }
    private fun routers(){
        addButton(body,"Updates und Automatisierungen",true){startActivity(Intent(this,OpsActivity::class.java))}
        section("ROUTER-PROFILE / SYSTEM")
        for(s in Sites.all){
            val r=fleet[s.id];val c=ui.card(highlight=online(s.id))
            ui.add(c,ui.label("Haus "+s.id,20f,bold=true),0)
            ui.add(c,ui.label(s.gateway,13f,ui.muted),4)
            if(online(s.id)&&r!=null){
                val ts=r.optString("TailscaleIP")
                ui.add(c,ui.label("Tailscale: "+if(ts.isBlank())"nicht erkannt" else ts,13f,ui.muted),6)
                val remote=when(r.optString("RemoteAdmin")){
                    "ready"->"Freigegeben · TCP 9445"
                    "configured"->"Konfiguriert · Listener noch nicht bereit"
                    "error"->"Konfigurationsfehler"
                    else->"Nicht freigegeben"
                }
                ui.add(c,ui.label("Fernverwaltung: "+remote,13f,if(r.optString("RemoteAdmin")=="ready")ui.success else ui.muted),3)
                dynamic(c,13f,top=3){
                    val uptime=fleet[s.id]?.optString("Uptime")?.toDoubleOrNull()
                    "Laufzeit: "+(uptime?.let{(it/3600).toLong().toString()+" h"}?:"unbekannt")
                }
                dynamic(c,13f,top=3){
                    "Verfügbarer RAM: "+(fleet[s.id]?.optString("MemoryAvailable")?.ifBlank{"unbekannt"}?:"unbekannt")
                }
            }
            ui.add(c,ui.label("Lokales Zertifikat: "+if(vault.fingerprint(s)!=null)"hinterlegt" else "fehlt",13f,ui.muted),8)
            ui.add(c,ui.label("Lokaler Admin-Schlüssel: "+if(hasAdmin(s))"hinterlegt" else "fehlt",13f,ui.muted),3)
            addButton(c,"Per QR-Code koppeln",true){pairingSite=s.id;if(!PairingUi.scan(this))pairingSite=null}
            addButton(c,"Zertifikat manuell koppeln"){Ui.fingerprint(this,s,vault){profileChanged()}}
            addButton(c,"Admin-Schlüssel hinterlegen"){adminKey(s)}
            ui.add(c,ui.label("Fernzugriffsprofil: "+(vault.remoteAddress(s)?:"nicht hinterlegt"),13f,ui.muted),10)
            addButton(c,"Tailscale-Adresse hinterlegen"){remoteAddressDialog(s)}
            if(site==s&&online(s.id)){
                val pin=vault.fingerprint(s)
                if(pin!=null)addButton(c,"Kopplungs-QR anzeigen"){PairingUi.show(this,s,pin)}
            }
            ui.add(body,c)
        }
        addButton(body,"Router aktualisieren"){load()}
        ui.add(body,ui.label("Lokaler Zugriff wird bevorzugt. Für Fernzugriff muss das Tailscale-VPN verbunden und dieses Handy auf dem Router freigegeben sein. Mobilfunk-Schreibfunktionen, WLAN und Backups folgen separat.",12f,ui.muted),14)
    }
    private fun readFleet(session:MasterSession):Map<String,JSONObject>{
        val all=session.api.call("/v1/admin/fleet").getJSONArray("Sites")
        val values=linkedMapOf<String,JSONObject>()
        for(i in 0 until all.length()){
            val r=all.getJSONObject(i);val house=r.getString("House")
            if(house in listOf("1","2"))values[house]=r
        }
        val own=values[session.route.site.id]?:throw IllegalStateException("Router-Identität fehlt in der Antwort.")
        require(own.optBoolean("Online")){"Router hat seinen Standort nicht bestätigt."}
        vault.learnRemoteAddress(session.route.site,own.optString("TailscaleIP"))
        return values
    }
    private fun readWithRetry(route:MasterRoute):Map<String,JSONObject>{
        var attempt=0
        while(true){
            try{return readFleet(connector.connect(route))}
            catch(e:Exception){
                connector.invalidate()
                // No retry on TLS/auth failures, no retry of POST. One
                // bounded retry of a read through a freshly validated route.
                if(!route.remote||attempt++>0||!RefreshPolicy.retryRead(e))throw e
                Log.w("G5TC-Master","Retrying read-only fleet status: "+e.javaClass.simpleName)
                Thread.sleep(600)
            }
        }
    }
    private fun verifiedBlacklist(change:JSONObject,values:Map<String,JSONObject>):Boolean?{
        val target=values[change.optString("House")]?:return null
        if(!target.optBoolean("Online"))return null
        val s=target.optJSONObject("S2S")?:return null
        if(!s.optBoolean("Installed")||s.optString("Error").isNotBlank())return null
        val a=s.optJSONArray("Blocked")?:return null
        val blocked=(0 until a.length()).map{a.getString(it)}
        return RefreshPolicy.blacklistConfirmed(change.optString("Action"),change.optString("IP"),blocked)
    }
    private fun load(change:JSONObject?=null){
        if(isDestroyed)return
        val writing=change!=null
        val intended=access
        if(writing){
            if(busy){Toast.makeText(this,"Eine Änderung läuft bereits.",Toast.LENGTH_SHORT).show();return}
            if(intended==null){Toast.makeText(this,"Zuerst Router-Status prüfen.",Toast.LENGTH_SHORT).show();return}
            busy=true;notice=null;error=null
        }else{
            if(busy||refreshing){reload=true;return}
            refreshing=true
        }
        // A read never disables controls or reconstructs the screen. A write
        // may queue behind the current read and only locks write controls.
        updateStatus();updateWriteControls()
        worker.execute{
            var result:Map<String,JSONObject>?=null
            var route:MasterRoute?=null
            var readFailure:String?=null
            var actionNotice:String?=null
            var actionError:String?=null
            if(change!=null){
                val chosen=intended!!
                var writeFailure:Exception?=null
                var sent=false
                try{
                    val session=connector.connect(chosen)
                    sent=true
                    // Exactly one explicit attempt. Never repeat a POST on a
                    // timeout or automatically send it via another router.
                    session.api.call("/v1/admin/manage",change)
                }catch(e:Exception){writeFailure=e;connector.invalidate()}
                try{
                    result=readWithRetry(chosen);route=chosen
                }catch(e:Exception){
                    readFailure="Statusabfrage: "+(e.message?:e.javaClass.simpleName)
                }
                val confirmed=result?.let{verifiedBlacklist(change,it)}
                when{
                    writeFailure==null&&change.optString("Action")=="manual-bind-mac"->
                        actionNotice="IPv6-MAC für "+change.optString("IP")+" gespeichert."
                    writeFailure is RouterHttpException&&change.optString("Action")=="manual-bind-mac"->
                        actionError=ManualDnsPolicy.bindingError(writeFailure.message)
                    writeFailure==null&&change.optString("Action")=="wol-wake"->actionNotice="Magic Packet gesendet. Gerätestart nicht bestätigt."
                    writeFailure==null&&change.optString("Action").startsWith("taildns-")->actionNotice="DNS-Freigabe verarbeitet. Router-Status und Client-DNS prüfen."
                    writeFailure==null&&confirmed==false->actionError="Router antwortete, aber der gewünschte Blacklist-Zustand ist nicht bestätigt."
                    writeFailure==null&&result==null->actionNotice="Änderung bestätigt; aktuelle Ansicht noch nicht abgeglichen."
                    writeFailure==null->actionNotice="Änderung bestätigt."
                    sent&&writeFailure !is RouterHttpException&&RefreshPolicy.retryRead(writeFailure)&&confirmed==true->
                        actionNotice="Antwort verloren, Blacklist-Zielzustand am Router bestätigt."
                    sent&&RefreshPolicy.retryRead(writeFailure)&&confirmed==false->
                        actionError="Antwort ausgeblieben; Blacklist-Zielzustand nicht erreicht. Bitte prüfen."
                    sent&&RefreshPolicy.retryRead(writeFailure)->
                        actionError="Antwort ausgeblieben. Ausführung nicht sicher bestätigt; keine automatische Wiederholung."
                    else->actionError=writeFailure.message?:"Aktion konnte nicht bestätigt werden."
                }
                if(writeFailure!=null)Log.w("G5TC-Master","Management response failed: "+writeFailure.javaClass.simpleName)
            }else{
                try{
                    val candidates=connector.routes(intended)
                    if(candidates.isEmpty())readFailure="Mit Heim-WLAN oder Tailscale verbinden. Router-Profil unter Router hinterlegen."
                    val errors=mutableListOf<String>()
                    for(candidate in candidates){
                        try{
                            result=readWithRetry(candidate);route=candidate;break
                        }catch(e:Exception){
                            errors.add((if(candidate.remote)"Tailscale" else "Lokal")+" · Haus "+candidate.site.id+": "+(e.message?:e.javaClass.simpleName))
                        }
                    }
                    if(result==null&&errors.isNotEmpty())readFailure=errors.joinToString("\n")
                }catch(e:Exception){readFailure=e.message?:"Router nicht erreichbar"}
            }
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                if(writing){busy=false;notice=actionNotice;error=actionError?:readFailure}
                else{refreshing=false;error=readFailure}
                val received=result
                if(received!=null&&route!=null){
                    access=route;site=route?.site;fleet=received
                    stale=false;lastSuccess=System.currentTimeMillis();failures=0
                }else{
                    // Keep the last authenticated data and label it stale.
                    // Never transform a timeout into an empty device list.
                    stale=true;failures=(failures+1).coerceAtMost(3)
                }
                render()
                if(visible){
                    handler.removeCallbacks(periodic)
                    handler.postDelayed(periodic,RefreshPolicy.pollDelay(access?.remote==true,failures))
                }
                if(reload&&!busy&&!refreshing){reload=false;load()}
            }
        }
    }
}
