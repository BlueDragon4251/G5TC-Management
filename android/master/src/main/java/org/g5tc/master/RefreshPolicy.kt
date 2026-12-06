package org.g5tc.master

import org.g5tc.common.RouterHttpException
import java.io.EOFException
import java.net.SocketException
import java.net.SocketTimeoutException
import javax.net.ssl.SSLException

/** Read-only requests may be repeated once after transport failures.
 * Authentication, certificate and validation failures are never retried. */
object RefreshPolicy {
    fun retryRead(error:Throwable):Boolean=when(error){
        is SSLException->false
        is RouterHttpException->error.status in setOf(408,502,503,504)
        is SocketTimeoutException,is SocketException,is EOFException->true
        else->false
    }
    fun blacklistConfirmed(action:String,ip:String,blocked:List<String>?):Boolean?{
        if(blocked==null||ip.isBlank())return null
        return when(action){
            "s2s-add"->ip in blocked
            "s2s-remove"->ip !in blocked
            else->null
        }
    }
    /** A volatile observation timestamp or countdown must not recreate controls.
     * Only the displayed identity/location/state of a row changes its structure. */
    fun deviceKey(id:String,house:String?,source:String,mac:String,ip:String,state:String,present:Boolean):List<Any?> =
        listOf(id,house,source,mac,ip,state,present)
    fun pollDelay(remote:Boolean,failures:Int):Long =
        if(failures>1)60000L else if(failures==1)30000L else if(remote)20000L else 15000L
}
