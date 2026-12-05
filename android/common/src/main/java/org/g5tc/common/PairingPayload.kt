package org.g5tc.common

/** A public certificate pin, not a login token or a URL. Never follow QR links. */
data class PairingPayload(val house: String, val fingerprint: String) {
    companion object {
        private val pattern = Regex("g5tc-pair:v1:([12]):([0-9a-f]{64})")
        fun parse(text: String): PairingPayload {
            val m = pattern.matchEntire(text) ?: throw IllegalArgumentException("Kein gültiger G5TC-Kopplungscode.")
            return PairingPayload(m.groupValues[1], m.groupValues[2])
        }
        fun encode(house: String, fingerprint: String): String {
            val result = "g5tc-pair:v1:" + house + ":" + Hex.pin(fingerprint)
            parse(result)
            return result
        }
    }
}
