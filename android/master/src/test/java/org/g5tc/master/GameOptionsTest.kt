package org.g5tc.master
import org.junit.Assert.*
import org.junit.Test

class GameOptionsTest {
    @Test fun durationAndMeasurementAge(){
        assertEquals(listOf(15,60,180,0),GameOptions.times)
        assertEquals("Bis zum Stoppen",GameOptions.duration(0))
        assertEquals("15 Minuten",GameOptions.duration(-1))
        assertTrue(GameOptions.fresh(100,1000))
        assertFalse(GameOptions.fresh(100,1001))
        assertFalse(GameOptions.fresh(1001,100))
        assertFalse(GameOptions.fresh(0,100))
    }
}
