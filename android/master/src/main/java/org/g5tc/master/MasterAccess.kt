package org.g5tc.master
import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import org.g5tc.common.*
import java.net.InetAddress

data class MasterRoute(val site:Site,val tailnet:String?=null) {
    val remote:Boolean get()=tailnet!=null
}
data class MasterSession(val route:MasterRoute,val api:RouterApi)

/** Route credentials only to a previously pinned local or VPN endpoint. */
class MasterAccess(private val context:Context,private val vault:Vault){
    private data class Cached(val route:MasterRoute,val network:Network,val pin:String,val token:String,val api:RouterApi)
    private var cached:Cached?=null
    fun invalidate(){cached=null}
    private fun credentials(s:Site):Pair<String,String>{
        val pin=vault.fingerprint(s)?:error("Zertifikat für Haus "+s.id+" koppeln.")
        val token=vault.getSecret("admin_"+s.id)?:error("Admin-Schlüssel für Haus "+s.id+" hinterlegen.")
        return pin to token
    }
    private fun vpnFor(address:String):Network{
        require(TailnetIPv4.valid(address)){"Ungültige Tailscale-Adresse."}
        val cm=context.getSystemService(ConnectivityManager::class.java)
        val network=cm.activeNetwork?:error("Tailscale auf dem Handy verbinden.")
        val caps=cm.getNetworkCapabilities(network)
        if(caps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN)!=true)error("Tailscale-VPN auf dem Handy verbinden.")
        val ip=InetAddress.getByAddress(TailnetIPv4.octets(address)!!.map{it.toByte()}.toByteArray())
        val routes=cm.getLinkProperties(network)?.routes.orEmpty()
        if(routes.none{it.destination.contains(ip)})error("VPN hat keine Route zum Router. Tailscale-Verbindung prüfen.")
        return network
    }
    fun routes(preferred:MasterRoute?):List<MasterRoute>{
        val out=mutableListOf<MasterRoute>()
        val local=runCatching{Sites.local(context)}.getOrNull()
        if(local!=null)out.add(MasterRoute(local.site))
        for(s in Sites.all.sortedBy{if(it==preferred?.site)0 else if(it.id=="2")1 else 2}){
            val address=vault.remoteAddress(s)?:continue
            if(TailnetIPv4.valid(address))out.add(MasterRoute(s,address))
        }
        return out.distinct()
    }
    fun connect(route:MasterRoute):MasterSession{
        val (pin,token)=credentials(route.site)
        val remote=route.tailnet
        val network=if(remote==null){
            val local=Sites.local(context)
            require(local.site==route.site){"WLAN-Standort gewechselt. Status aktualisieren."}
            local.network
        }else{
            require(vault.remoteAddress(route.site)==remote){"Tailscale-Adresse geändert. Status aktualisieren."}
            vpnFor(remote)
        }
        // Reuse the TLS context while revalidating the current route and
        // credentials for each request. Never reuse it for another profile.
        val old=cached
        if(old!=null&&old.route==route&&old.network==network&&old.pin==pin&&old.token==token)
            return MasterSession(route,old.api)
        val api=if(remote==null)RouterApi(LocalRouter(route.site,network),pin,token)
            else RouterApi.remote(route.site,network,remote,pin,token)
        cached=Cached(route,network,pin,token,api)
        return MasterSession(route,api)
    }
}
