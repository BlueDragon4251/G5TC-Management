package org.g5tc.common

/** Preserve the original registration across the signed in-place app upgrade.
 * If two legacy site tokens differ, do not silently discard either identity.
 */
object RoamingIdentity {
    fun select(local:String?,other:String?):String? {
        require(local==null||other==null||local==other){
            "Zwei unterschiedliche alte Geräteidentitäten. Vor der Zusammenführung muss der Administrator die alten Registrierungen klären."
        }
        return local?:other
    }
}
