package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.Gravity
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
    private val worker=Executors.newSingleThreadExecutor()
    private var site:Site?=null
    private var access:MasterRoute?=null
    private var fleet:Map<String,JSONObject> = emptyMap()
    private var error:String?=null
    private var busy=false
    private var reload=false
    private var pairingSite:String?=null
    private var selected=0
    private val handler=Handler(Looper.getMainLooper())
    private var visible=false
    private val periodic=object:Runnable{
        override fun run(){
            if(!visible)return
            if(!busy)load()
            handler.postDelayed(this,15000)
        }
    }
    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        vault=Vault(this);ui=BlueUi(this,dark)
        pairingSite=savedInstanceState?.getString("pairingSite")
        selected=(savedInstanceState?.getInt("page")?:0).coerceIn(0,3)
        val root=ui.root()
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
        body=ui.column();ui.add(root,body,16)
        render()
        ui.add(root,ui.label("BlueIT · G5TC Master 0.5.0",12f,ui.muted),24)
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
        if(target!=null)PairingUi.accept(this,target,vault,raw){load()}
    }
    override fun onResume(){super.onResume();visible=true;load();handler.removeCallbacks(periodic);handler.postDelayed(periodic,15000)}
    override fun onPause(){visible=false;handler.removeCallbacks(periodic);super.onPause()}
    override fun onDestroy(){handler.removeCallbacks(periodic);worker.shutdownNow();super.onDestroy()}
    private fun adminKey(s:Site){
        val input=EditText(this).apply{hint="64 Hex-Zeichen";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD}
        val dialog=AlertDialog.Builder(this).setTitle("Admin-Schlüssel · Haus "+s.id)
            .setMessage("Vom eigenen Router-Terminal beziehen. Niemals an Companion-Nutzer weitergeben.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        dialog.setOnShowListener{dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            try{vault.putSecret("admin_"+s.id,Hex.token(input.text.toString()));dialog.dismiss();load()}
            catch(e:Exception){input.error=e.message?:"Ungültiger Schlüssel"}
        }}
        dialog.show()
    }
    private fun hasAdmin(s:Site)=try{vault.getSecret("admin_"+s.id)!=null}catch(_:Exception){false}
    private fun go(page:Int){selected=page;render()}
    private fun section(s:String){ui.add(body,ui.brand(s),12)}
    private fun online(house:String)=fleet[house]?.optBoolean("Online")==true
    private fun statusLabel(state:String)=when(state){
        "active"->"Schutz aktiv";"paused"->"Werbepause";"fallback"->"DNS-Ersatzbetrieb"
        "pending"->"Ausstehend";"off"->"Deaktiviert";else->"Unbekannt"
    }
    private fun action(house:String,action:String,ip:String="",mac:String="",id:String="",seconds:Int=0,confirm:Boolean=false){
        load(JSONObject().put("House",house).put("Action",action).put("IP",ip).put("MAC",mac)
            .put("ID",id).put("Seconds",seconds).put("Confirm",confirm))
    }
    private fun addButton(parent:LinearLayout,label:String,primary:Boolean=false,danger:Boolean=false,enabled:Boolean=true,click:()->Unit){
        ui.add(parent,ui.button(label,primary,danger,click).apply{isEnabled=!busy&&enabled},8)
    }
    private fun confirm(title:String,message:String,run:()->Unit){
        AlertDialog.Builder(this).setTitle(title).setMessage(message).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Bestätigen"){_,_->run()}.show()
    }
    private fun ipDialog(house:String,title:String,withMac:Boolean=false,done:(String,String)->Unit){
        val site=Sites.all.first{it.id==house}
        val fields=ui.column()
        val ip=EditText(this).apply{hint=site.prefix+"100";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS}
        fields.addView(ip)
        val mac=EditText(this).apply{hint="MAC-Adresse (optional)";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS}
        if(withMac)fields.addView(mac)
        val d=AlertDialog.Builder(this).setTitle(title).setView(fields).setNegativeButton("Abbrechen",null)
            .setPositiveButton("Speichern",null).create()
        d.setOnShowListener{d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
            val value=ip.text.toString().trim()
            val tail=value.removePrefix(site.prefix)
            val n=tail.toIntOrNull()
            if(!value.startsWith(site.prefix)||n==null||n !in 2..254||value!=site.prefix+n){
                ip.error="Nur lokale Host-IP in Haus "+house;return@setOnClickListener
            }
            val address=if(withMac)mac.text.toString().trim().lowercase() else ""
            if(address.isNotEmpty()&&!address.matches(Regex("([0-9a-f]{2}:){5}[0-9a-f]{2}"))){
                mac.error="Ungültige MAC-Adresse";return@setOnClickListener
            }
            d.dismiss();done(value,address)
        }}
        d.show()
    }
    private fun render(){
        val local=site
        subtitle.text=when{
            access?.remote==true->"Tailscale · Haus "+local?.id+" · "+access?.tailnet
            local!=null->"Lokaler Zugang · Haus "+local.id+" · "+local.gateway
            else->"Kein verifizierter Router-Zugang"
        }
        nav.removeAllViews()
        nav.addView(ui.tabs(listOf("Start","Geräte","Netz","Router"),selected){go(it)})
        body.removeAllViews()
        if(busy)ui.add(body,ui.label("Anfrage läuft…",13f,ui.accent),0)
        if(error!=null)ui.add(body,ui.label(error.orEmpty(),13f,ui.warning),6)
        when(selected){
            0->overview()
            1->devices()
            2->network()
            3->routers()
        }
    }
    private fun overview(){
        section("SYSTEMSTATUS / BEIDE STANDORTE")
        val card=ui.card(highlight=true)
        ui.add(card,ui.label(fleet.values.count{it.optBoolean("Online")}.toString()+" / 2 Router erreichbar",24f,ui.accent,true),0)
        ui.add(card,ui.label("Verifizierte Management-Verbindungen. Ein pausierter Site-to-Site-Tunnel ist separat davon.",13f,ui.muted),6)
        addButton(card,"Status aktualisieren",true){load()}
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
            }else ui.add(c,ui.label(row?.optString("Error")?.takeIf{it.isNotBlank()}?:"Router-Profil einrichten",13f,ui.muted),8)
            ui.add(body,c)
        }
    }
    private data class Seen(val house:String,val row:JSONObject)
    private fun devices(){
        section("HOME PROTECT / GEMEINSAME GERÄTE")
        addButton(body,"Geräte aktualisieren",true){load()}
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
        val placements=groups.map{(id,records)->
            val chosen=DevicePlacement.choose(records.map{Observation(it.house,it.row.optLong("LastSeen"),it.row.optBoolean("Present"))})
            val target=records.firstOrNull{it.house==chosen}?:records.first()
            Triple(id,chosen,target)
        }
        for(house in listOf("1","2","unknown")){
            section(if(house=="unknown")"STANDORT NICHT BESTÄTIGT" else "HAUS "+house)
            val matching=placements.filter{(it.second?:"unknown")==house}
            if(matching.isEmpty())ui.add(body,ui.label("Keine zuletzt hier erkannten Companion-Geräte.",13f,ui.muted),4)
            for((id,where,entry)in matching){
                val d=entry.row;val state=d.optString("State")
                val c=ui.card(highlight=d.optBoolean("Present")&&where!=null)
                ui.add(c,ui.label(d.optString("MAC"),17f,bold=true),0)
                val ip=d.optString("IP")
                ui.add(c,ui.label(if(ip.isBlank())"Keine aktuelle IPv4-Zuordnung" else ip,13f,ui.muted),4)
                val location=if(where==null)"Standort nicht bestätigt" else if(d.optBoolean("Present"))"Kürzlich in Haus "+where+" erkannt" else "Zuletzt in Haus "+where+" gesehen"
                ui.add(c,ui.label(location,13f,ui.muted),4)
                ui.add(c,ui.label(statusLabel(state)+(if(state=="paused")" · "+d.optInt("Remaining")+" s" else ""),14f,if(state=="active")ui.success else ui.warning,true),8)
                if(state=="paused")addButton(c,"Schutz fortsetzen",true){action(entry.house,"device-resume",id=id)}
                else addButton(c,"60 Sekunden pausieren",true){action(entry.house,"device-pause",id=id,seconds=60)}
                addButton(c,"Registrierung entfernen",danger=true){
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
                addButton(c,"IPv4-Gerät hinzufügen",true){
                    ipDialog(s.id,"Manuelles Adblock-Gerät"){ip,_->action(s.id,"manual-add",ip=ip)}
                }
                addButton(c,"IPv6-MAC zuordnen"){
                    ipDialog(s.id,"IPv6-MAC-Zuordnung",true){ip,mac->
                        if(mac.isEmpty())Toast.makeText(this,"MAC-Adresse erforderlich",Toast.LENGTH_LONG).show()
                        else action(s.id,"manual-bind-mac",ip=ip,mac=mac)
                    }
                }
                if(manual==null||manual.length()==0)ui.add(c,ui.label("Keine manuellen Geräte",13f,ui.muted),8)
                else for(i in 0 until manual.length()){
                    val ip=manual.getString(i)
                    ui.add(c,ui.label(ip,15f,bold=true),14)
                    addButton(c,"Pausieren · 1 Minute"){action(s.id,"manual-pause",ip=ip,seconds=60)}
                    addButton(c,"Schutz fortsetzen"){action(s.id,"manual-resume",ip=ip)}
                    addButton(c,"Entfernen",danger=true){confirm("Manuellen Eintrag entfernen?",ip){action(s.id,"manual-remove",ip=ip)}}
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
                if(active)addButton(c,"Site-to-Site pausieren",danger=true){
                    confirm("Verbindung pausieren?","Nur die standortübergreifende Weiterleitung dieses Routers wird pausiert."){action(s.id,"s2s-pause")}
                }
                else addButton(c,"Site-to-Site aktivieren",true,enabled=bothReady){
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
                    line.addView(ui.button("Entfernen",danger=true){
                        confirm("IP-Ausschluss entfernen?","Das Gerät "+ip+" kann bei aktivem Site-to-Site wieder erreichbar werden."){action(s.id,"s2s-remove",ip=ip)}
                    }.apply{isEnabled=!busy})
                    ui.add(c,line,6)
                }
                addButton(c,"Lokale IP ausschließen",true){
                    ipDialog(s.id,"Site-to-Site-Ausschluss"){ip,_->action(s.id,"s2s-add",ip=ip)}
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
            try{vault.setRemoteAddress(s,input.text.toString());d.dismiss();load()}
            catch(e:Exception){input.error=e.message?:"Ungültige Tailscale-IP"}
        }}
        d.show()
    }
    private fun routers(){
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
                val uptime=r.optString("Uptime").toDoubleOrNull()
                if(uptime!=null)ui.add(c,ui.label("Laufzeit: "+(uptime/3600).toLong()+" h",13f,ui.muted),3)
                ui.add(c,ui.label("Verfügbarer RAM: "+r.optString("MemoryAvailable").ifBlank{"unbekannt"},13f,ui.muted),3)
            }
            ui.add(c,ui.label("Lokales Zertifikat: "+if(vault.fingerprint(s)!=null)"hinterlegt" else "fehlt",13f,ui.muted),8)
            ui.add(c,ui.label("Lokaler Admin-Schlüssel: "+if(hasAdmin(s))"hinterlegt" else "fehlt",13f,ui.muted),3)
            addButton(c,"Per QR-Code koppeln",true){pairingSite=s.id;if(!PairingUi.scan(this))pairingSite=null}
            addButton(c,"Zertifikat manuell koppeln"){Ui.fingerprint(this,s,vault){load()}}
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
        ui.add(body,ui.label("Lokaler Zugriff wird bevorzugt. Für Fernzugriff muss das Tailscale-VPN verbunden und dieses Handy auf dem Router freigegeben sein. Mobilfunk-Schreibfunktionen, WLAN, Backups und WOL folgen separat.",12f,ui.muted),14)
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
    private fun load(change:JSONObject?=null){
        if(isDestroyed)return
        if(busy){if(change==null)reload=true;return}
        val intended=access
        busy=true;error=null;render()
        worker.execute{
            var result:Map<String,JSONObject> = emptyMap()
            var route:MasterRoute?=null
            var failure:String?=null
            val connector=MasterAccess(this,vault)
            try{
                if(change!=null){
                    val selected=intended?:throw IllegalStateException("Zuerst einen Router verifizieren.")
                    val session=connector.connect(selected)
                    // Never fail over a write after an ambiguous timeout.
                    try{session.api.call("/v1/admin/manage",change)}
                    catch(e:Exception){failure=e.message?:"Aktion konnte nicht bestätigt werden."}
                    try{result=readFleet(session);route=session.route}
                    catch(e:Exception){if(failure==null)failure=e.message?:"Status nicht bestätigt."}
                }else{
                    val candidates=connector.routes(intended)
                    if(candidates.isEmpty())failure="Mit Heim-WLAN oder Tailscale verbinden. Router-Profil unter Router hinterlegen."
                    val errors=mutableListOf<String>()
                    for(candidate in candidates){
                        try{
                            val session=connector.connect(candidate)
                            result=readFleet(session);route=session.route;break
                        }catch(e:Exception){
                            errors.add((if(candidate.remote)"Tailscale" else "Lokal")+" · Haus "+candidate.site.id+": "+(e.message?:"Nicht erreichbar"))
                        }
                    }
                    if(route==null&&errors.isNotEmpty())failure=errors.joinToString("\n")
                }
            }catch(e:Exception){failure=e.message?:"Router nicht erreichbar"}
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                busy=false;access=route;site=route?.site;fleet=result;error=failure;render()
                if(reload){reload=false;load()}
            }
        }
    }
}
