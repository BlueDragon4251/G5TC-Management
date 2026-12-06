package org.g5tc.common
/** Only canonical IPv4 literals from Tailscale's CGNAT range. */
object TailnetIPv4 {
    fun octets(address:String):List<Int>?{
        val pieces=address.split('.')
        if(pieces.size!=4)return null
        return pieces.map{piece->
            if(!piece.matches(Regex("0|[1-9][0-9]{0,2}")))return null
            val n=piece.toIntOrNull()?:return null
            if(n !in 0..255)return null
            n
        }
    }
    fun valid(address:String):Boolean{
        val n=octets(address)?:return false
        return n[0]==100&&n[1] in 64..127
    }
}
