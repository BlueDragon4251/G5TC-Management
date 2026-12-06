package org.g5tc.common

import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.LuminanceSource
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.nio.ByteBuffer

object QrDecoder {
    /** Camera Y planes may have row padding; never assume rowStride == width. */
    fun luminance(buffer:ByteBuffer,width:Int,height:Int,rowStride:Int,pixelStride:Int):ByteArray {
        require(width in 1..8192 && height in 1..8192 && width.toLong()*height<=16_777_216L)
        require(rowStride>0 && pixelStride>0)
        val data=buffer.duplicate()
        val base=data.position()
        val last=base.toLong()+(height-1L)*rowStride+(width-1L)*pixelStride
        require(last<data.limit() && (width-1L)*pixelStride<rowStride)
        val result=ByteArray(width*height)
        for(y in 0 until height){
            val offset=base+y*rowStride
            if(pixelStride==1){
                data.position(offset);data.get(result,y*width,width)
            }else for(x in 0 until width)result[y*width+x]=data.get(offset+x*pixelStride)
        }
        return result
    }
    private fun decode(source:LuminanceSource):String?{
        val reader=QRCodeReader()
        return try{reader.decode(BinaryBitmap(HybridBinarizer(source)),mapOf(DecodeHintType.TRY_HARDER to true)).text}
        catch(_:ReaderException){null}
    }
    fun fromYuv(bytes:ByteArray,width:Int,height:Int):String?=
        decode(PlanarYUVLuminanceSource(bytes,width,height,0,0,width,height,false))
    fun fromRgb(pixels:IntArray,width:Int,height:Int):String?=
        decode(RGBLuminanceSource(width,height,pixels))
}
