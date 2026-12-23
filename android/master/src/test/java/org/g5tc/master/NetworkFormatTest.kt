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
    @Test fun signalAndPairing(){
        assertNull(NetworkFormat.signal("0 dBm"))
        assertNull(NetworkFormat.signal("-1 dBm"))
        assertEquals(-62,NetworkFormat.signal("-62 dBm"))
        val a="a".repeat(64)
        val b="b".repeat(64)
        val base="G5L1|$a|$b|"
        assertNull(LaptopPairing.parse("G5L1|$a|$a|-"))
        assertNull(LaptopPairing.parse(base+"192.168.8.1"))
        assertNull(LaptopPairing.parse(base+"-|wrong"))
        assertEquals("dfe54dbd4f62ac6c410bfdcb51ee7d9735deaa5af2e271d49bf2ed6adc86e98d",LaptopPairing.parse(base+"-")?.id)
        assertEquals(LaptopPairing.parse(base+"-")?.id,LaptopPairing.parse(base+"100.88.44.2")?.id)
    }
}
