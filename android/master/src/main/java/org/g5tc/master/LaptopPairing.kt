package org.g5tc.master

import org.g5tc.common.TailnetIPv4
import java.security.MessageDigest

internal data class LaptopPairing(val first:String,val second:String,val tail:String){
    val id:String get()=MessageDigest.getInstance("SHA-256")
        .digest("g5pc1|$first|$second".toByteArray(Charsets.US_ASCII))
        .joinToString(""){"%02x".format(it.toInt() and 255)}
    companion object{
        fun parse(qr:String):LaptopPairing?{
            val parts=qr.split('|')
            if(parts.size!=4||parts[0]!="G5L1"||parts[1]==parts[2])return null
            if(!parts.slice(1..2).all{it.matches(Regex("[0-9a-f]{64}"))})return null
            if(parts[3]!="-"&&!TailnetIPv4.valid(parts[3]))return null
            return LaptopPairing(parts[1],parts[2],parts[3].takeUnless{it=="-"}.orEmpty())
        }
    }
}
