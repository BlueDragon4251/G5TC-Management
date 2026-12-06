package org.g5tc.common
import org.junit.Assert.*
import org.junit.Test
class RoamingIdentityTest {
    @Test fun preserveOldHouse2Token(){
        assertEquals("original",RoamingIdentity.select(null,"original"))
        assertEquals("original",RoamingIdentity.select("original",null))
        assertEquals("original",RoamingIdentity.select("original","original"))
    }
    @Test fun newIdentityOnlyWhenBothAbsent(){assertNull(RoamingIdentity.select(null,null))}
    @Test fun conflictingIdentitiesNotOverwritten(){
        try{RoamingIdentity.select("one","two");fail("silently replaced old identity")}catch(_:IllegalArgumentException){}
    }
}
