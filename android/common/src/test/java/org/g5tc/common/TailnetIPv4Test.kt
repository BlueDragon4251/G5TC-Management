package org.g5tc.common
import org.junit.Assert.*
import org.junit.Test
class TailnetIPv4Test {
    @Test fun acceptsCanonicalTailnetIPv4(){
        for(s in listOf("100.64.0.1","100.122.233.24","100.127.255.254"))assertTrue(s,TailnetIPv4.valid(s))
    }
    @Test fun rejectsAnythingElse(){
        for(s in listOf("100.63.255.255","100.128.0.1","8.8.8.8","192.168.254.1","100.064.1.1","100.64.1.256","https://100.64.1.1","100.64.1.1:9445","100.64.1.1/32","100.64.1.1\n","example.org","100.64..1","fd7a::1",""))assertFalse(s,TailnetIPv4.valid(s))
    }
}
