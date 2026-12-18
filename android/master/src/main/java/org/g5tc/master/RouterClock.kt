package org.g5tc.master

import kotlin.math.abs
import kotlin.math.roundToLong

internal object RouterClock {
    // Compare epochs at the midpoint of a short authenticated round trip.
    // Avoid reporting drift during a network stall or a phone clock change.
    fun offset(server:Long,start:Long,end:Long,elapsed:Long):Long?{
        if(server<=0L||elapsed !in 0L..5000L||end<start||abs(end-start-elapsed)>250L)return null
        return server-(start+(end-start)/2)
    }
    fun warning(delta:Long)=abs(delta)>60_000L
    fun label(delta:Long):String {
        val sec=(abs(delta)/1000.0).roundToLong()
        if(sec==0L)return "Router und Handy sind zeitgleich"
        val unit=if(sec>=3600)"${sec/3600} h ${sec/60%60} min ${sec%60} s"
            else if(sec>=60)"${sec/60} min ${sec%60} s" else "$sec s"
        return "Router geht ca. $unit "+if(delta>0)"vor" else "nach"
    }
    fun corrected(rawMs:Long,midpoint:Long,ageMs:Long,delta:Long):Long =
        if(ageMs>=0)midpoint-ageMs else rawMs-delta
}
