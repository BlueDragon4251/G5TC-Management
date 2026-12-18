package org.g5tc.master

import org.junit.Assert.*
import org.junit.Test

class RouterClockTest {
    @Test fun offsetAndAge(){
        val real=1797632200000L
        assertEquals(3600000L,RouterClock.offset(real+3600000,real-200,real+200,400))
        assertEquals(-7200000L,RouterClock.offset(real-7200000,real,real,0))
        assertFalse(RouterClock.warning(-60000))
        assertTrue(RouterClock.warning(60001))
        assertNull(RouterClock.offset(real,real,real+7000,7000))
        assertNull(RouterClock.offset(real,real,real+3600000,50))
        assertEquals(real-60000,RouterClock.corrected(real+3540000,real,-1,3600000))
        assertEquals(real-60000,RouterClock.corrected(real+3540000,real,60000,0))
    }
}
