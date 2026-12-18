package org.g5tc.common

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONObject
import java.net.Inet4Address
import java.net.Proxy
import java.net.URL
import java.security.KeyStore
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

data class Site(val id: String, val prefix: String, val gateway: String)
data class LocalRouter(val site: Site, val network: Network)

object Sites {
    val all = listOf(Site("1", "192.168.8.", "192.168.8.1"), Site("2", "192.168.254.", "192.168.254.1"))
    @Suppress("DEPRECATION")
    fun local(context: Context): LocalRouter {
        val cm = context.getSystemService(ConnectivityManager::class.java)
        for (network in cm.allNetworks) {
            val cap = cm.getNetworkCapabilities(network) ?: continue
            if (!cap.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) continue
            val lp = cm.getLinkProperties(network) ?: continue
            for (site in all) {
                val address = lp.linkAddresses.any { it.address is Inet4Address && it.prefixLength == 24 && it.address.hostAddress.orEmpty().startsWith(site.prefix) }
                val route = lp.routes.any { it.isDefaultRoute && it.gateway?.hostAddress == site.gateway }
                if (address && route) return LocalRouter(site, network)
            }
        }
        throw IllegalStateException("Verbinde dich mit dem WLAN in Haus 1 oder Haus 2.")
    }
}

object Hex {
    fun encode(b: ByteArray): String = b.joinToString("") { "%02x".format(it.toInt() and 255) }
    fun pin(input: String): String {
        val s = input.filterNot { it == ':' || it.isWhitespace() }.lowercase()
        require(s.matches(Regex("[0-9a-f]{64}"))) { "Der SHA-256-Fingerabdruck muss 64 Hex-Zeichen enthalten." }
        return s
    }
    fun token(input: String): String {
        val s = input.trim().lowercase()
        require(s.matches(Regex("[0-9a-f]{64}"))) { "Ungültiger Zugangsschlüssel." }
        return s
    }
}

/** Separate app sandboxes and Android Keystore keys; never store root or SSH credentials. */
class Vault(context: Context) {
    private val prefs = context.getSharedPreferences("router_trust_v1", Context.MODE_PRIVATE)
    private val alias = "g5tc-local-vault-v1"
    @Synchronized private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(alias, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }
    fun fingerprint(site: Site): String? = prefs.getString("pin_" + site.id, null)
    fun remoteAddress(site:Site):String?=prefs.getString("remote_"+site.id,null)
    fun setRemoteAddress(site:Site,address:String){
        val value=address.trim()
        require(value.isEmpty()||TailnetIPv4.valid(value)){"Eine gültige Tailscale-IPv4-Adresse (100.64.0.0/10) eingeben."}
        val editor=prefs.edit()
        if(value.isEmpty())editor.remove("remote_"+site.id).putBoolean("remote_disabled_"+site.id,true)
        else editor.putString("remote_"+site.id,value).remove("remote_disabled_"+site.id)
        check(editor.commit()){"Speichern fehlgeschlagen."}
    }
    fun learnRemoteAddress(site:Site,address:String){
        if(TailnetIPv4.valid(address)&&remoteAddress(site)==null&&!prefs.getBoolean("remote_disabled_"+site.id,false))setRemoteAddress(site,address)
    }
    fun setFingerprint(site: Site, value: String) {
        check(prefs.edit().putString("pin_" + site.id, Hex.pin(value)).commit()) { "Speichern fehlgeschlagen." }
    }
    @Synchronized fun putSecret(name: String, secret: String) {
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, key())
        c.updateAAD(name.toByteArray(Charsets.UTF_8))
        val encrypted = c.doFinal(secret.toByteArray(Charsets.UTF_8))
        val data = Base64.encodeToString(c.iv + encrypted, Base64.NO_WRAP)
        check(prefs.edit().putString(name, data).commit()) { "Speichern fehlgeschlagen." }
    }
    @Synchronized fun getSecret(name: String): String? {
        val data = prefs.getString(name, null) ?: return null
        val b = Base64.decode(data, Base64.NO_WRAP)
        require(b.size > 28)
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, b.copyOfRange(0, 12)))
        c.updateAAD(name.toByteArray(Charsets.UTF_8))
        return c.doFinal(b.copyOfRange(12, b.size)).toString(Charsets.UTF_8)
    }
    companion object { private val identityLock=Any() }
    fun hasIdentity():Boolean = synchronized(identityLock) {
        getSecret("self_shared")!=null || Sites.all.any{getSecret("self_"+it.id)!=null}
    }
    fun selfToken(site: Site): String = synchronized(identityLock) {
        getSecret("self_shared")?.let { return@synchronized it }
        val here=getSecret("self_"+site.id)
        val other=Sites.all.first{it.id!=site.id}
        val token=RoamingIdentity.select(here,getSecret("self_"+other.id))
            ?:Hex.encode(ByteArray(32).also { SecureRandom().nextBytes(it) })
        putSecret("self_shared",token)
        token
    }
    /** Learn a second public pin only from an already pinned router response.
     * Never overwrite a previously trusted, different pin silently.
     */
    fun learnPeer(site:Site,response:JSONObject):Boolean{
        val house=response.optString("PeerHouse")
        val pin=response.optString("PeerPin")
        if(house.isEmpty()&&pin.isEmpty())return true
        val peer=Sites.all.firstOrNull{it.id==house&&it.id!=site.id}?:return false
        val normalized=try{Hex.pin(pin)}catch(_:IllegalArgumentException){return false}
        synchronized(identityLock){
            val old=fingerprint(peer)
            if(old!=null&&old!=normalized)return false
            if(old==null)setFingerprint(peer,normalized)
        }
        return true
    }
}

class RouterHttpException(val status:Int,message:String):IllegalStateException(message)

class RouterApi private constructor(
    private val site:Site, private val network:Network, private val endpoint:String,
    private val remote:Boolean, pin:String, private val token:String
) {
    constructor(local:LocalRouter,pin:String,token:String):this(local.site,local.network,local.site.gateway,false,pin,token)
    companion object {
        fun remote(site:Site,network:Network,address:String,pin:String,token:String):RouterApi {
            require(TailnetIPv4.valid(address)){"Ungültige Tailscale-Adresse."}
            return RouterApi(site,network,address,true,pin,token)
        }
    }
    private val expected = Hex.pin(pin)
    private val tls = SSLContext.getInstance("TLS").apply {
        init(null, arrayOf<X509TrustManager>(object : X509TrustManager {
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                throw CertificateException("Client certificate not supported")
            }
            override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                val leaf = chain?.firstOrNull() ?: throw CertificateException("Missing router certificate")
                leaf.checkValidity()
                val actual = Hex.encode(MessageDigest.getInstance("SHA-256").digest(leaf.encoded))
                if (!MessageDigest.isEqual(actual.toByteArray(), expected.toByteArray())) throw CertificateException("Router-Fingerabdruck stimmt nicht.")
                val ips = leaf.subjectAlternativeNames?.filter { it.size >= 2 && it[0] == 7 }?.map { it[1].toString() }.orEmpty()
                if (site.gateway !in ips) throw CertificateException("Router-IP stimmt nicht.")
            }
        }), null)
    }
    fun call(path: String, body: JSONObject? = null): JSONObject {
        require(path in setOf("/v1/self", "/v1/self/enroll", "/v1/self/remove", "/v1/self/pause", "/v1/self/resume", "/v1/admin", "/v1/admin/action", "/v1/admin/fleet", "/v1/admin/manage", "/v1/admin/dns/read", "/v1/admin/dns/write","/v1/admin/ops"))
        if(remote)require(path in setOf("/v1/admin/fleet","/v1/admin/manage","/v1/admin/dns/read","/v1/admin/dns/write","/v1/admin/ops")){"Fernzugriff nur für Master-Verwaltung."}
        // Bind to the selected Wi-Fi or VPN network. No redirects or HTTP proxy.
        val conn=network.openConnection(URL("https://"+endpoint+":"+(if(remote)"9445" else "9443")+path),Proxy.NO_PROXY) as HttpsURLConnection
        conn.sslSocketFactory=tls.socketFactory
        if(remote){
            // The original certificate identifies the LAN IP, not the VPN IP.
            // Verify the exact requested endpoint and original LAN identity.
            // The trust manager independently enforces the stored leaf pin.
            val verifier=HttpsURLConnection.getDefaultHostnameVerifier()
            conn.hostnameVerifier=HostnameVerifier{host,session->
                host==endpoint&&verifier.verify(site.gateway,session)
            }
        }
        // LAN connections retain the normal hostname verifier.
        conn.instanceFollowRedirects = false
        conn.connectTimeout = if(remote)15000 else 4000
        conn.readTimeout = when(path){"/v1/admin/ops"->45000;"/v1/admin/manage","/v1/admin/dns/read","/v1/admin/dns/write"->145000;"/v1/admin/fleet"->if(remote)45000 else 30000;else->20000}
        conn.useCaches = false
        conn.setRequestProperty("X-Home-Protect", "1")
        conn.setRequestProperty("Authorization", "Bearer " + token)
        conn.setRequestProperty("Accept", "application/json")
        try {
            if (body != null) {
                val bytes = body.toString().toByteArray(Charsets.UTF_8)
                conn.requestMethod = "POST"
                conn.setRequestProperty("Content-Type", "application/json")
                conn.setFixedLengthStreamingMode(bytes.size)
                conn.doOutput = true
                conn.outputStream.use { it.write(bytes) }
            }
            val code = conn.responseCode
            val input = if (code in 200..299) conn.inputStream else conn.errorStream
            val result = input?.bufferedReader()?.use { it.readText() } ?: "{}"
            val json = JSONObject(result)
            if (code !in 200..299) throw RouterHttpException(code,json.optString("Error", "Router-Fehler " + code))
            val expectedHouse=if(path=="/v1/admin/ops"||path=="/v1/admin/dns/read"||path=="/v1/admin/dns/write"){
                val target=body?.optString("House")?:error("Ziel fehlt")
                require(Sites.all.any{it.id==target}){"Ungültiges Ziel"}
                target
            }else site.id
            if (json.has("House") && json.getString("House") != expectedHouse) throw IllegalStateException("Falscher Standort.")
            return json
        } finally { conn.disconnect() }
    }
}
