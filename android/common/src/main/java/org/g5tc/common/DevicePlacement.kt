package org.g5tc.common

/** Group a shared identity at the most recently verified observation.
 * A stored DHCP address is never taken as proof that a device is present.
 */
data class Observation(val house:String,val lastSeen:Long,val present:Boolean)
object DevicePlacement {
    fun choose(observations:List<Observation>):String? {
        val seen=observations.filter{it.lastSeen>0}
        if(seen.isEmpty())return null
        val live=seen.filter{it.present}
        val candidates=if(live.isNotEmpty())live else seen
        val top=candidates.maxOf{it.lastSeen}
        val houses=candidates.filter{it.lastSeen==top}.map{it.house}.distinct()
        return houses.singleOrNull()
    }
}
