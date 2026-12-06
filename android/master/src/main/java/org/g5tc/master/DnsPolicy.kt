package org.g5tc.master

/** Pure helpers for the AdGuard screen; no implicit changes to existing rules. */
object DnsPolicy {
    fun splitRules(text:String):List<String> =
        if(text.isEmpty())emptyList() else text.replace("\r\n","\n").split('\n')
    fun validRules(rules:List<String>):Boolean {
        if(rules.size>500)return false
        var total=0
        for(rule in rules){
            val bytes=rule.toByteArray(Charsets.UTF_8).size
            total+=bytes
            if(bytes>2048||total>64*1024||rule.any{it=='\r'||it=='\n'||it=='\u0000'})return false
        }
        return true
    }
    fun blockedPercent(queries:Long,blocked:Long):Double? =
        if(queries<=0||blocked<0||blocked>queries)null else 100.0*blocked/queries
    fun reason(raw:String):String=when{
        raw=="FilteredBlackList"->"Blockiert · Filterliste"
        raw=="NotFilteredWhiteList"->"Erlaubt · Ausnahme"
        raw.startsWith("Filtered")->"Gefiltert · "+raw
        raw=="NotFilteredNotFound"||raw=="NotFiltered"->"Nicht gefiltert"
        raw.startsWith("Rewrite")->"DNS-Umschreibung"
        else->raw.ifBlank{"Unbekannt"}
    }
}
