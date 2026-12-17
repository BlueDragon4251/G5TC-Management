package org.g5tc.master

import org.junit.Assert.*
import org.junit.Test

class ManualDnsPolicyTest {
    @Test fun requiresCurrentManualEntryInTargetHouse(){
        val ip="192.168.8.42"
        assertFalse(ManualDnsPolicy.canBind(ip,null,true,false))
        assertFalse(ManualDnsPolicy.canBind(ip,emptyList(),true,false))
        assertFalse(ManualDnsPolicy.canBind(ip,listOf("192.168.254.42"),true,false))
        assertFalse(ManualDnsPolicy.canBind(ip,listOf(ip),false,false))
        assertFalse(ManualDnsPolicy.canBind(ip,listOf(ip),true,true))
        assertTrue(ManualDnsPolicy.canBind(ip,listOf(ip),true,false))
    }

    @Test fun acceptsOnlyNonzeroUnicastMac(){
        val expected="02:ab:cd:ef:12:34"
        assertEquals(expected,ManualDnsPolicy.normalizeMac(" 02:AB:CD:EF:12:34 "))
        assertEquals(expected,ManualDnsPolicy.normalizeMac("02-AB-CD-EF-12-34"))
        for(input in listOf("", "ff:ff:ff:ff:ff:ff", "01:11:22:33:44:55",
            "00:00:00:00:00:00", "02:00:00:00:00", "02:gg:00:00:00:00")){
            assertNull(ManualDnsPolicy.normalizeMac(input))
        }
    }

    @Test fun explainsLeaseMismatchAndPreservesUnrelatedErrors(){
        assertTrue(ManualDnsPolicy.bindingError("MAC must match a DHCP lease").contains("DHCP"))
        assertEquals("Unauthorized",ManualDnsPolicy.bindingError("Unauthorized"))
    }
}
