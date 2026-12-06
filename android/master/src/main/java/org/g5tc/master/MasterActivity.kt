package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.util.concurrent.Executors

/** Local administration only. Saved profiles do not imply remote reachability. */
class MasterActivity:Activity(){
    private lateinit var vault:Vault
    private lateinit var ui:BlueUi
    private lateinit var nav:LinearLayout
    private lateinit var body:LinearLayout
    private lateinit var subtitle:TextView
    private val worker=Executors.newSingleThreadExecutor()
    private var site:Site?=null
    private var data:JSONObject?=null
    private var error:String?=null
    private var busy=false
    private var reload=false
    private var pairingSite:String?=null
    private var selected=0
    override fun onCreate(savedInstanceState:Bundle?){
        val dark=Appearance.isDark(this)
        setTheme(if(dark)R.style.Theme_BlueIT_Dark else R.style.Theme_BlueIT_Light)
        super.onCreate(savedInstanceState)
        vault=Vault(this);ui=BlueUi(this,dark)
        pairingSite=savedInstanceState?.getString("pairingSite")
        selected=(savedInstanceState?.getInt("page")?:0).coerceIn(0,2)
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
        ui.add(root,ui.label("BlueIT · G5TC Master 0.3.0",12f,ui.muted),24)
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
    override fun onResume(){super.onResume();load()}
    override fun onDestroy(){worker.shutdownNow();super.onDestroy()}
    private fun adminKey(s:Site){
        val input=EditText(this).apply{
            hint="64 Hex-Zeichen";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
        }
        val dialog=AlertDialog.Builder(this).setTitle("Admin-Schlüssel · Haus "+s.id)
            .setMessage("Vom eigenen Router-Terminal beziehen. Niemals an Companion-Nutzer weitergeben.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern",null).create()
        dialog.setOnShowListener{
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener{
                try{vault.putSecret("admin_"+s.id,Hex.token(input.text.toString()));dialog.dismiss();load()}
                catch(e:Exception){input.error=e.message?:"Ungültiger Schlüssel"}
            }
        }
        dialog.show()
    }
    private fun hasAdmin(s:Site)=try{vault.getSecret("admin_"+s.id)!=null}catch(_:Exception){false}
    private fun go(page:Int){selected=page;render()}
    private fun section(s:String){ui.add(body,ui.brand(s),12)}
    private fun statusLabel(state:String)=when(state){
        "active"->"Schutz aktiv";"paused"->"Werbepause";"fallback"->"DNS-Ersatzbetrieb"
        "pending"->"Ausstehend";"off"->"Deaktiviert";else->"Unbekannt"
    }
    private fun render(){
        val snapshot=data
        val local=site
        subtitle.text=if(local==null)"Kein Heimnetz erkannt" else "Haus "+local.id+" · "+local.gateway
        nav.removeAllViews()
        nav.addView(ui.tabs(listOf("Übersicht","Geräte","Router"),selected){go(it)})
        body.removeAllViews()
        if(selected==0){
            section("SYSTEMSTATUS")
            val overview=ui.card(highlight=true)
            ui.add(overview,ui.label(when{
                busy->"Verbindung wird geprüft"
                snapshot==null->"Router nicht verifiziert"
                snapshot.optBoolean("Healthy")->"DNS bereit"
                else->"DNS im Ersatzbetrieb"
            },24f,if(snapshot?.optBoolean("Healthy")==true&&!busy)ui.success else ui.ink,true),0)
            ui.add(overview,ui.label(if(busy)"Status wird aktualisiert…" else error?:if(local==null)"Verbinde dich mit dem Heim-WLAN." else "Lokale HTTPS-Verbindung · Haus "+local.id,14f,ui.muted),6)
            val devices=snapshot?.optJSONArray("Devices")
            val registered=devices?.length()?:0
            var active=0
            if(devices!=null)for(i in 0 until devices.length())if(devices.optJSONObject(i)?.optString("State")=="active")active++
            if(snapshot!=null){
                val metrics=LinearLayout(this).apply{orientation=LinearLayout.HORIZONTAL}
                for((value,label)in listOf(registered.toString() to "Registriert",active.toString() to "Aktiv")){
                    val metric=ui.column()
                    metric.addView(ui.label(value,28f,ui.accent,true))
                    metric.addView(ui.label(label,12f,ui.muted))
                    metrics.addView(metric,LinearLayout.LayoutParams(0,-2,1f))
                }
                ui.add(overview,metrics,18)
            }
            ui.add(overview,ui.button("Status aktualisieren",true){load()}.apply{isEnabled=!busy},14)
            ui.add(body,overview)
            section("STANDORTE")
            Sites.all.forEach{s->
                val online=local==s&&snapshot!=null
                val card=ui.card(highlight=online)
                ui.add(card,ui.label("Haus "+s.id,20f,bold=true),0)
                ui.add(card,ui.label(s.gateway,13f,ui.muted),4)
                val label=when{
                    online->"Lokal verifiziert"
                    local==s->"Lokal erkannt · Einrichtung prüfen"
                    vault.fingerprint(s)!=null->"Profil gespeichert · nicht geprüft"
                    else->"Nicht gekoppelt"
                }
                ui.add(card,ui.label(label,13f,if(online)ui.success else ui.muted,true),8)
                ui.add(card,ui.button(if(online)"Geräte verwalten" else "Router-Einstellungen"){go(if(online)1 else 2)},12)
                ui.add(body,card)
            }
            ui.add(body,ui.label("Fernverwaltung beider Häuser, Wake-on-LAN und Site-to-Site sind in dieser Version noch nicht verfügbar.",13f,ui.muted),14)
        }else if(selected==1){
            section("HOME PROTECT / GERÄTE")
            if(snapshot==null){
                ui.add(body,ui.label(error?:"Lokalen Router zuerst verbinden.",15f,ui.muted))
                ui.add(body,ui.button("Router koppeln"){go(2)})
                ui.add(body,ui.button("Erneut prüfen",true){load()}.apply{isEnabled=!busy})
                return
            }
            val list=snapshot.optJSONArray("Devices")
            ui.add(body,ui.label("Haus "+local?.id+" · "+(list?.length()?:0)+" Registrierungen",14f,ui.muted))
            ui.add(body,ui.button("Geräte aktualisieren"){load()}.apply{isEnabled=!busy})
            if(list==null||list.length()==0)ui.add(body,ui.label("Keine Companion-Geräte registriert.",15f,ui.muted))
            else for(i in 0 until list.length()){
                val d=list.getJSONObject(i);val mac=d.getString("MAC")
                val state=d.optString("State")
                val card=ui.card()
                ui.add(card,ui.label(mac,18f,bold=true),0)
                ui.add(card,ui.label(statusLabel(state)+(if(state=="paused")" · "+d.optInt("Remaining")+" s" else ""),14f,
                    if(state=="active")ui.success else ui.warning,true),6)
                if(state=="paused"){
                    ui.add(card,ui.button("Schutz fortsetzen",true){load(JSONObject().put("MAC",mac).put("Action","resume"))}.apply{isEnabled=!busy},14)
                }else{
                    ui.add(card,ui.button("60 Sekunden pausieren",true){load(JSONObject().put("MAC",mac).put("Action","pause").put("Seconds",60))}.apply{isEnabled=!busy},14)
                }
                ui.add(card,ui.button("Registrierung entfernen",danger=true){
                    AlertDialog.Builder(this).setTitle("Gerät abmelden?")
                        .setMessage("Nur diese Home-Protect-Registrierung wird entfernt.")
                        .setNegativeButton("Abbrechen",null).setPositiveButton("Entfernen"){_,_->load(JSONObject().put("MAC",mac).put("Action","remove"))}.show()
                }.apply{isEnabled=!busy},8)
                ui.add(body,card)
            }
        }else{
            section("ROUTER-PROFILE")
            Sites.all.forEach{s->
                val card=ui.card(highlight=local==s)
                ui.add(card,ui.label("Haus "+s.id,20f,bold=true),0)
                ui.add(card,ui.label(s.gateway,13f,ui.muted),4)
                ui.add(card,ui.label("Zertifikat: "+if(vault.fingerprint(s)!=null)"hinterlegt" else "fehlt",13f,ui.muted),8)
                ui.add(card,ui.label("Admin-Schlüssel: "+if(hasAdmin(s))"hinterlegt" else "fehlt",13f,ui.muted),3)
                ui.add(card,ui.button("Per QR-Code koppeln",true){pairingSite=s.id;if(!PairingUi.scan(this))pairingSite=null}.apply{isEnabled=!busy},14)
                ui.add(card,ui.button("Zertifikat manuell koppeln"){Ui.fingerprint(this,s,vault){load()}}.apply{isEnabled=!busy},8)
                ui.add(card,ui.button("Admin-Schlüssel hinterlegen"){adminKey(s)}.apply{isEnabled=!busy},8)
                if(local==s&&snapshot!=null){
                    val pin=vault.fingerprint(s)
                    if(pin!=null)ui.add(card,ui.button("Kopplungs-QR anzeigen"){PairingUi.show(this,s,pin)}.apply{isEnabled=!busy},8)
                }
                ui.add(body,card)
            }
            ui.add(body,ui.button("Lokalen Router aktualisieren"){load()}.apply{isEnabled=!busy},14)
            if(error!=null)ui.add(body,ui.label(error.orEmpty(),13f,ui.warning),10)
        }
    }
    private fun load(action:JSONObject?=null){
        if(isDestroyed)return
        if(busy){if(action==null)reload=true;return}
        val intended=site
        busy=true;render()
        worker.execute{
            var result:JSONObject?=null;var localSite:Site?=null;var failure:String?=null
            try{
                val local=Sites.local(this);localSite=local.site
                if(action!=null&&localSite!=intended)throw IllegalStateException("WLAN gewechselt; Aktion abgebrochen.")
                val pin=vault.fingerprint(local.site)?:throw IllegalStateException("Zertifikat für diesen Standort koppeln.")
                val token=vault.getSecret("admin_"+local.site.id)?:throw IllegalStateException("Admin-Schlüssel hinterlegen.")
                val api=RouterApi(local,pin,token)
                if(action!=null)api.call("/v1/admin/action",action)
                result=api.call("/v1/admin")
            }catch(e:Exception){failure=e.message?:"Router nicht erreichbar"}
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                busy=false;site=localSite;data=result;error=failure;render()
                if(reload){reload=false;load()}
            }
        }
    }
}
