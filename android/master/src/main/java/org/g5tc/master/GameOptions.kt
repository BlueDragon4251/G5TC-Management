package org.g5tc.master

internal object GameOptions {
    val times=listOf(15,60,180,0)
    fun duration(minutes:Int)=when(minutes){
        0->"Bis zum Stoppen"
        60->"1 Stunde"
        180->"3 Stunden"
        else->"15 Minuten"
    }
    fun fresh(at:Long,now:Long)=at>0&&now>=at&&now-at<=900
}
