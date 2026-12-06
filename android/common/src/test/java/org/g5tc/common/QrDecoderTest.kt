package org.g5tc.common

import com.google.zxing.BarcodeFormat
import com.google.zxing.qrcode.QRCodeWriter
import java.nio.ByteBuffer
import org.junit.Assert.*
import org.junit.Test

class QrDecoderTest {
    private val payload="g5tc-pair:v1:2:"+"ab".repeat(32)
    @Test fun rgbQrRoundTrip(){
        val n=256
        val m=QRCodeWriter().encode(payload,BarcodeFormat.QR_CODE,n,n)
        val pixels=IntArray(n*n){i->if(m[i%n,i/n])0xff000000.toInt() else 0xffffffff.toInt()}
        assertEquals(payload,QrDecoder.fromRgb(pixels,n,n))
    }
    @Test fun paddedCameraFrameRoundTrip(){
        val n=256;val stride=n+16
        val m=QRCodeWriter().encode(payload,BarcodeFormat.QR_CODE,n,n)
        val bytes=ByteArray(stride*n){0x55}
        for(y in 0 until n)for(x in 0 until n)bytes[y*stride+x]=if(m[x,y])0 else 0xff.toByte()
        val view=ByteBuffer.wrap(bytes)
        assertEquals(payload,QrDecoder.fromYuv(QrDecoder.luminance(view,n,n,stride,1),n,n))
        assertEquals(0,view.position())
    }
    @Test fun nonUnitPixelStrideAndOffset(){
        val buffer=ByteBuffer.wrap(byteArrayOf(99,1,0,2,0,99,3,0,4))
        buffer.position(1)
        assertArrayEquals(byteArrayOf(1,2,3,4),QrDecoder.luminance(buffer,2,2,5,2))
    }
    @Test fun rejectTruncatedFrame(){
        try{QrDecoder.luminance(ByteBuffer.wrap(ByteArray(2)),2,2,2,1);fail("truncated frame accepted")}
        catch(_:IllegalArgumentException){}
    }
    @Test fun blankImageReturnsNull(){
        assertNull(QrDecoder.fromRgb(IntArray(128*128){0xffffffff.toInt()},128,128))
    }
}
