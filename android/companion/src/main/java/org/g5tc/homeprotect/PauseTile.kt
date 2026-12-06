package org.g5tc.homeprotect

import android.os.Handler
import android.os.Looper
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import org.g5tc.common.*
import org.json.JSONObject
import java.util.concurrent.atomic.AtomicBoolean

class PauseTile : TileService() {
    private val busy=AtomicBoolean(false)
    override fun onStartListening(){super.onStartListening();update(false)}
    override fun onClick(){super.onClick();update(true)}
    private fun update(change:Boolean){
        if(!busy.compareAndSet(false,true))return
        Thread {
            var state=Tile.STATE_UNAVAILABLE
            var label="Home Protect"
            try {
                val local=Sites.local(this)
                val vault=Vault(this)
                val pin=vault.fingerprint(local.site)?:error("Nicht gekoppelt")
                if(!vault.hasIdentity())error("Nicht registriert")
                val token=vault.selfToken(local.site)
                val api=RouterApi(local,pin,token)
                var result=api.call("/v1/self")
                vault.learnPeer(local.site,result)
                if(result.optBoolean("Registered")&&result.optBoolean("Authorized")&&!result.optBoolean("Legacy")){
                    if(change){
                        val paused=result.optString("State")=="paused"
                        result=if(paused)api.call("/v1/self/resume",JSONObject()) else api.call("/v1/self/pause",JSONObject().put("Seconds",60))
                    }
                    val paused=result.optString("State")=="paused"
                    label=if(paused)"Werbepause" else "Werbung 1 Min."
                    state=if(paused)Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
                }
            }catch(_:Exception){}
            Handler(Looper.getMainLooper()).post {
                qsTile?.apply { this.state=state;this.label=label;updateTile() }
                busy.set(false)
            }
        }.start()
    }
}
