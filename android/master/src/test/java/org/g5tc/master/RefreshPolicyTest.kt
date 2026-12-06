package org.g5tc.master
import org.junit.Assert.*
import org.junit.Test
import org.g5tc.common.RouterHttpException
import java.net.SocketTimeoutException
import java.net.ConnectException
import javax.net.ssl.SSLHandshakeException
class RefreshPolicyTest {
    @Test fun onlyTransientReadsRetried(){
        assertTrue(RefreshPolicy.retryRead(SocketTimeoutException("connect")))
        assertTrue(RefreshPolicy.retryRead(ConnectException("unavailable")))
        assertTrue(RefreshPolicy.retryRead(RouterHttpException(503,"temporary")))
        assertFalse(RefreshPolicy.retryRead(RouterHttpException(401,"auth")))
        assertFalse(RefreshPolicy.retryRead(RouterHttpException(403,"denied")))
        assertFalse(RefreshPolicy.retryRead(SSLHandshakeException("pin")))
        assertFalse(RefreshPolicy.retryRead(IllegalArgumentException("invalid")))
    }
    @Test fun blacklistRequiresAuthoritativeTargetState(){
        val ip="192.168.254.38"
        assertEquals(true,RefreshPolicy.blacklistConfirmed("s2s-add",ip,listOf(ip)))
        assertEquals(false,RefreshPolicy.blacklistConfirmed("s2s-add",ip,emptyList()))
        assertEquals(true,RefreshPolicy.blacklistConfirmed("s2s-remove",ip,emptyList()))
        assertEquals(false,RefreshPolicy.blacklistConfirmed("s2s-remove",ip,listOf(ip)))
        assertNull(RefreshPolicy.blacklistConfirmed("s2s-remove",ip,null))
        assertNull(RefreshPolicy.blacklistConfirmed("device-remove",ip,emptyList()))
    }
    @Test fun rowStructureChangesOnlyForVisibleIdentityAndState(){
        val first=RefreshPolicy.deviceKey("id","2","2","mac","ip","active",true)
        assertEquals(first,RefreshPolicy.deviceKey("id","2","2","mac","ip","active",true))
        assertNotEquals(first,RefreshPolicy.deviceKey("id","1","1","mac","ip","active",true))
        assertNotEquals(first,RefreshPolicy.deviceKey("id","2","2","mac","ip","paused",true))
    }
    @Test fun pollingBacksOffOnFailures(){
        assertEquals(15000L,RefreshPolicy.pollDelay(false,0))
        assertEquals(20000L,RefreshPolicy.pollDelay(true,0))
        assertEquals(30000L,RefreshPolicy.pollDelay(true,1))
        assertEquals(60000L,RefreshPolicy.pollDelay(true,2))
    }
}
