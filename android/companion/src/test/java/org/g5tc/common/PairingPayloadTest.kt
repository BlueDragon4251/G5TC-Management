package org.g5tc.common
import org.junit.Assert.*
import org.junit.Test
class PairingPayloadTest {
    private val pin="ab".repeat(32)
    @Test fun roundTrip(){
        for(house in listOf("1","2")){
            val p=PairingPayload.parse(PairingPayload.encode(house,pin))
            assertEquals(house,p.house);assertEquals(pin,p.fingerprint)
        }
    }
    @Test fun manualNormalization(){
        val spaced=pin.chunked(2).joinToString(":\n").uppercase()
        assertEquals(pin,PairingPayload.parse(PairingPayload.encode("2",spaced)).fingerprint)
    }
    @Test fun rejectUntrustedPayloads(){
        for(s in listOf("https://example.org", "g5tc-pair:v1:3:"+pin,
            "g5tc-pair:v1:2:n"+pin,"g5tc-pair:v1:2:"+pin+":token",
            "g5tc-pair:v2:2:"+pin,"g5tc-pair:v1:2:"+pin+"\n")){
            try { PairingPayload.parse(s);fail("accepted invalid payload") }catch(_:IllegalArgumentException){}
        }
    }
    @Test fun rejectExtraNonHex(){
        try{ Hex.pin("n"+pin);fail("accepted invalid pin") }catch(_:IllegalArgumentException){}
    }
}
