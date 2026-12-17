package org.g5tc.master

internal object ManualDnsPolicy {
    private val unicast=Regex("[0-9a-f][02468ace](:[0-9a-f]{2}){5}")

    fun normalizeMac(input:String):String? =
        input.trim().lowercase().replace('-',':').takeIf{
            unicast.matches(it) && it!="00:00:00:00:00:00"
        }

    fun canBind(ip:String,registered:List<String>?,online:Boolean,stale:Boolean):Boolean =
        online && !stale && ip.isNotBlank() && registered?.contains(ip)==true

    fun bindingError(message:String?):String = when(message){
        "MAC must match a DHCP lease" -> "MAC und IPv4-Adresse passen zu keinem aktuellen DHCP-Eintrag. Prüfe die MAC-Adresse des Geräts in diesem Netzwerk."
        "already managed by Home Protect" -> "Home Protect verwaltet dieses Gerät bereits."
        "invalid MAC" -> "Der Router hat die MAC-Adresse abgelehnt."
        "operation failed or timed out; refresh router status before retrying" ->
            "Zuordnung unbestätigt. Aktualisiere die Geräte und prüfe den IPv4-Eintrag sowie mögliche doppelte MAC-Zuordnungen."
        else -> message ?: "IPv6-MAC-Zuordnung nicht bestätigt."
    }
}
