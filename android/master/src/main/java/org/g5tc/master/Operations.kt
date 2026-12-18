package org.g5tc.master

import android.content.Context
import org.g5tc.common.Vault
import org.json.JSONObject

internal object Rollout {
    fun order(target:String) = when(target){
        "both" -> listOf("2","1")
        "1","2" -> listOf(target)
        else -> error("Unbekanntes Haus")
    }
    fun complete(confirmed:String,version:String,target:String,phase:String,healthy:Boolean):Boolean =
        confirmed.isNotBlank() && version==confirmed && target==confirmed && phase=="success" && healthy

    fun aligned(one:String,two:String,synced:Boolean) = one.length==64 && one==two && synced
}

internal class Operations(context:Context){
    private val access=MasterAccess(context,Vault(context))
    private val routes=mutableMapOf<String,MasterRoute>()

    fun request(house:String,action:String="status",args:JSONObject=JSONObject()):JSONObject{
        val body=args.put("House",house).put("Action",action)
        val write=action=="install" || action=="rules"
        val options=if(write)listOf(routes[house]?:error("Haus $house zuerst aktualisieren."))
            else access.routes(null).sortedBy{if(it.site.id==house)0 else 1}
        var failure:Exception?=null
        for(route in options){
            try{
                val reply=access.connect(route).api.call("/v1/admin/ops",body)
                check(reply.getString("House")==house){"Falsches Haus"}
                routes[house]=route
                return reply
            }catch(e:Exception){
                access.invalidate()
                failure=e
                // A lost response must never repeat an installation or a write.
                if(write)break
            }
        }
        throw IllegalStateException("Haus $house · "+(failure?.message?:"WLAN oder Tailscale verbinden."))
    }

    fun install(plan:List<Pair<String,JSONObject>>,show:(String)->Unit){
        for((h,f) in plan){
            val version=f.getString("Version")
            show("Haus $h · Signatur und Download prüfen …")
            request(h,"install",JSONObject().put("Version",version).put("SHA256",f.getString("SHA256")).put("Channel",f.getString("Channel")))
            val deadline=android.os.SystemClock.elapsedRealtime()+365000L
            var done=false
            while(android.os.SystemClock.elapsedRealtime()<deadline){
                Thread.sleep(5000)
                val s=try{request(h)}catch(e:Exception){show("Haus $h · Warte auf Verbindung …");continue}
                val u=s.getJSONObject("Update")
                val phase=u.optString("Phase")
                val target=u.optString("Target")
                check(target==version){"Haus $h · Anderer Updateauftrag. Abgebrochen."}
                show("Haus $h · "+u.optString("Detail"))
                check(phase !in listOf("failed","rollback","recovery-required")){"Haus $h · $phase · "+u.optString("Detail")}
                if(!Rollout.complete(version,s.optString("Version"),target,phase,s.optBoolean("Healthy")))continue
                if(plan.size>1){
                    show("Haus $h · Prüfe Geräteabgleich …")
                    val peer=try{request(if(h=="2")"1" else "2")}catch(_:Exception){continue}
                    if(!peer.optBoolean("Healthy")||!Rollout.aligned(s.optString("Registry"),peer.optString("Registry"),s.optBoolean("Synced")&&peer.optBoolean("Synced")))continue
                }
                done=true
                break
            }
            check(done){"Haus $h · Ergebnis offen. Status aktualisieren. Weitere Installationen gestoppt."}
        }
    }
}
