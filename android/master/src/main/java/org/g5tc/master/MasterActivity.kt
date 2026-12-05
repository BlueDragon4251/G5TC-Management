package org.g5tc.master

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.text.InputType
import android.widget.*
import org.g5tc.common.*
import org.json.JSONObject
import java.util.concurrent.Executors

/** Separate local administrator MVP. Remote/multi-site write operations are intentionally not enabled. */
class MasterActivity : Activity(){
    private lateinit var vault:Vault
    private lateinit var root:LinearLayout
    private lateinit var status:TextView
    private lateinit var rows:LinearLayout
    private val worker=Executors.newSingleThreadExecutor()
    private var site:Site?=null
    private var busy=false
    private var pairingSite:String?=null
    override fun onCreate(savedInstanceState:Bundle?){
        super.onCreate(savedInstanceState)
        vault=Vault(this);root=Ui.root(this)
        pairingSite=savedInstanceState?.getString("pairingSite")
        Ui.add(root,Ui.label(this,"G5TC Master",30f,bold=true),0)
        Ui.add(root,Ui.label(this,"Lokale Administration · erste Version",15f,Ui.muted))
        Sites.all.forEach { s ->
            val card=Ui.card(this)
            Ui.add(card,Ui.label(this,"Haus "+s.id,20f,bold=true),0)
            Ui.add(card,Ui.label(this,s.gateway,14f,Ui.muted))
            Ui.add(card,Ui.button(this,"Per QR-Code koppeln"){pairingSite=s.id;PairingUi.scan(this)})
            Ui.add(card,Ui.button(this,"Zertifikat manuell koppeln"){Ui.fingerprint(this,s,vault){load()}})
            Ui.add(card,Ui.button(this,"Admin-Schlüssel hinterlegen"){adminKey(s)})
            Ui.add(root,card)
        }
        status=Ui.label(this,"Mit einem Heim-WLAN verbinden.",16f,Ui.muted)
        Ui.add(root,status,22)
        Ui.add(root,Ui.button(this,"Lokalen Router aktualisieren"){load()})
        rows=Ui.column(this);Ui.add(root,rows)
        Ui.add(root,Ui.label(this,"Verwaltet ausschließlich Home-Protect-Registrierungen. Fernadministration beider Standorte, Site-to-Site und WOL folgen separat.",13f,Ui.muted),24)
    }
    override fun onSaveInstanceState(outState:Bundle){
        outState.putString("pairingSite",pairingSite);super.onSaveInstanceState(outState)
    }
    @Deprecated("Native Activity scanner callback")
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?){
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode!=com.google.zxing.integration.android.IntentIntegrator.REQUEST_CODE)return
        val target=Sites.all.firstOrNull{it.id==pairingSite}
        pairingSite=null
        val raw=PairingUi.result(requestCode,resultCode,data)?:return
        if(target!=null)PairingUi.accept(this,target,vault,raw){load()}
    }
    override fun onResume(){super.onResume();load()}
    override fun onDestroy(){worker.shutdownNow();super.onDestroy()}
    private fun adminKey(s:Site){
        val input=EditText(this).apply{hint="64 Hex-Zeichen";inputType=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD}
        AlertDialog.Builder(this).setTitle("Admin-Schlüssel für Haus "+s.id)
            .setMessage("Vom Router-Terminal beziehen. Niemals mit normalen Companion-Nutzern teilen.")
            .setView(input).setNegativeButton("Abbrechen",null).setPositiveButton("Speichern"){_,_->
                try{vault.putSecret("admin_"+s.id,Hex.token(input.text.toString()));load()}catch(e:Exception){Toast.makeText(this,e.message,Toast.LENGTH_LONG).show()}
            }.show()
    }
    private fun load(action:JSONObject?=null){
        if(busy||isDestroyed)return
        val intended=site
        busy=true;status.text="Router wird geprüft…"
        worker.execute {
            var result:JSONObject?=null;var localSite:Site?=null;var error:String?=null
            try{
                val local=Sites.local(this);localSite=local.site
                if(action!=null&&localSite!=intended)throw IllegalStateException("WLAN gewechselt; Aktion abgebrochen.")
                val pin=vault.fingerprint(local.site)?:throw IllegalStateException("Zertifikat für diesen Standort koppeln.")
                val token=vault.getSecret("admin_"+local.site.id)?:throw IllegalStateException("Admin-Schlüssel hinterlegen.")
                val api=RouterApi(local,pin,token)
                if(action!=null)api.call("/v1/admin/action",action)
                result=api.call("/v1/admin")
            }catch(e:Exception){error=e.message?:"Nicht erreichbar"}
            runOnUiThread{
                if(isDestroyed)return@runOnUiThread
                busy=false;site=localSite;rows.removeAllViews()
                val data=result
                if(data==null){status.text=error;return@runOnUiThread}
                status.text="Haus "+localSite?.id+" · DNS "+if(data.optBoolean("Healthy"))"bereit" else "Ersatzbetrieb"
                // Only after a successful authenticated and pinned TLS request.
                if(localSite!=null){
                    val verifiedSite=localSite
                    val verifiedPin=vault.fingerprint(verifiedSite)
                    if(verifiedPin!=null)Ui.add(rows,Ui.button(this,"Kopplungs-QR für dieses Haus anzeigen"){
                        PairingUi.show(this,verifiedSite,verifiedPin)
                    })
                }
                val list=data.optJSONArray("Devices")
                if(list==null||list.length()==0)Ui.add(rows,Ui.label(this,"Keine Companion-Geräte registriert.",15f,Ui.muted))
                else for(i in 0 until list.length()){
                    val d=list.getJSONObject(i);val mac=d.getString("MAC")
                    val card=Ui.card(this)
                    Ui.add(card,Ui.label(this,mac,17f,bold=true),0)
                    Ui.add(card,Ui.label(this,d.getString("State")+" · "+d.optInt("Remaining")+" s",14f,Ui.muted))
                    Ui.add(card,Ui.button(this,"60 Sekunden pausieren"){load(JSONObject().put("MAC",mac).put("Action","pause").put("Seconds",60))})
                    Ui.add(card,Ui.button(this,"Schutz fortsetzen"){load(JSONObject().put("MAC",mac).put("Action","resume"))})
                    Ui.add(card,Ui.button(this,"Registrierung entfernen"){
                        AlertDialog.Builder(this).setTitle("Gerät abmelden?").setNegativeButton("Abbrechen",null)
                            .setPositiveButton("Entfernen"){_,_->load(JSONObject().put("MAC",mac).put("Action","remove"))}.show()
                    })
                    Ui.add(rows,card)
                }
            }
        }
    }
}
