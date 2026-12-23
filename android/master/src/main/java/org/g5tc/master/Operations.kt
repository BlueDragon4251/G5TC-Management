package org.g5tc.master

import android.content.Context
import android.os.SystemClock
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

    private val clockCache=context.getSharedPreferences("eventTimes",Context.MODE_PRIVATE)

    // Request extended status independently. A 0.7.0 peer only understands
    // the original status reply while a two-house update is in progress.
    fun status(house:String,check:String?=null):JSONObject{
        val basic=request(house,if(check==null)"status" else "check",
            if(check==null)JSONObject() else JSONObject().put("Channel",check))
        if(basic.optString("Version")=="0.7.0")return basic
        val details=runCatching{request(house,"inspect")}.getOrNull()?:return basic
        if(details.optString("Version")!=basic.optString("Version"))return details
        if(check!=null){
            details.put("Offer",basic.optJSONObject("Offer"))
            details.put("Available",basic.optBoolean("Available"))
        }
        // The extra clock field is only sent on the new action. Older
        // gateways keep decoding the ordinary inspect/status responses.
        if(details.optString("Version") !in listOf("0.7.0","0.7.1")){
            runCatching{request(house,"clock-inspect").optJSONObject("Info")?.optJSONObject("Clock")}.getOrNull()?.let{
                details.optJSONObject("Info")?.put("Clock",it)
            }
        }
        return details
    }

    private fun measure(house:String,s:JSONObject,start:Long,end:Long,elapsed:Long){
        val info=s.optJSONObject("Info")?:return
        val delta=RouterClock.offset(info.optLong("NowMs"),start,end,elapsed)?:return
        info.put("Offset",delta)
        val rows=s.optJSONArray("Events")?:return
        val ages=info.optJSONArray("Ages")
        val prefix="h$house/"
        val keys=mutableSetOf<String>()
        val edit=clockCache.edit()
        for(i in 0 until rows.length()){
            val row=rows.getJSONObject(i)
            val raw=row.getLong("At")*1000L
            val key=prefix+raw+"/"+row.getString("Message").hashCode()
            val age=ages?.optLong(i,-1L)?:-1L
            val corrected=RouterClock.corrected(raw,start+(end-start)/2,age,delta)
            val displayed=if(age>=0)corrected else clockCache.getLong(key,corrected)
            // Preserve first estimate for legacy events across a later clock fix.
            edit.putLong(key,displayed)
            keys.add(key)
            row.put("DisplayMs",displayed).put("Estimated",age<0)
        }
        clockCache.all.keys.filter{it.startsWith(prefix)&&it !in keys}.forEach{edit.remove(it)}
        edit.apply()
    }

    fun request(house:String,action:String="status",args:JSONObject=JSONObject()):JSONObject{
        val body=args.put("House",house).put("Action",action)
        val write=action=="network-change"||action in setOf("install","rules","backup-policy","backup-now","clock-enable","clock-disable")
        val options=if(write)listOf(routes[house]?:error("Haus $house zuerst aktualisieren."))
            else access.routes(null).sortedBy{if(it.site.id==house)0 else 1}
        var failure:Exception?=null
        for(route in options){
            try{
                val api=access.connect(route).api
                val elapsed=SystemClock.elapsedRealtime()
                val start=System.currentTimeMillis()
                val reply=api.call("/v1/admin/ops",body)
                val end=System.currentTimeMillis()
                val duration=SystemClock.elapsedRealtime()-elapsed
                check(reply.getString("House")==house){"Falsches Haus"}
                if(action=="inspect")measure(house,reply,start,end,duration)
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
