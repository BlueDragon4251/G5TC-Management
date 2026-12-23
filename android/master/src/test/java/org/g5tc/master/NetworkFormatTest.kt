package org.g5tc.master

import org.junit.Assert.*
import org.junit.Test

class NetworkFormatTest{
    @Test fun missingIsNotIdle(){
        assertEquals("–",NetworkFormat.rate(-1))
        assertEquals("0 kbit/s",NetworkFormat.rate(0))
        assertEquals("–",NetworkFormat.unit(-1,"ms"))
    }
    @Test fun bounds(){
        assertNull(NetworkFormat.cap("0"))
        assertNull(NetworkFormat.cap("2001"))
        assertEquals(2,NetworkFormat.cap("2"))
        assertNull(NetworkFormat.key("a".repeat(63)))
        assertNull(NetworkFormat.key("z".repeat(64)))
        assertEquals("ab".repeat(32),NetworkFormat.key("AB".repeat(32)))
    }
}
