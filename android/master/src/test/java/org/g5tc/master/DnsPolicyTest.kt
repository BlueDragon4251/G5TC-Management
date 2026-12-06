package org.g5tc.master
import org.junit.Assert.*
import org.junit.Test
class DnsPolicyTest {
    @Test fun keepsExistingRuleLines(){
        val text="! Kommentar\n||example.org^\n\n@@||example.net^"
        assertEquals(text,DnsPolicy.splitRules(text).joinToString("\n"))
        assertTrue(DnsPolicy.validRules(DnsPolicy.splitRules(text)))
        assertTrue(DnsPolicy.splitRules("").isEmpty())
    }
    @Test fun rejectsOversizeWithoutTruncation(){
        assertFalse(DnsPolicy.validRules(List(501){"x"}))
        assertFalse(DnsPolicy.validRules(listOf("x".repeat(2049))))
        assertFalse(DnsPolicy.validRules(listOf("a\nb")))
        assertFalse(DnsPolicy.validRules(List(100){"ä".repeat(500)}))
    }
    @Test fun statsDoNotInventRates(){
        assertEquals(20.0,DnsPolicy.blockedPercent(100,20)!!,0.0001)
        assertNull(DnsPolicy.blockedPercent(0,0))
        assertNull(DnsPolicy.blockedPercent(10,11))
    }
}
