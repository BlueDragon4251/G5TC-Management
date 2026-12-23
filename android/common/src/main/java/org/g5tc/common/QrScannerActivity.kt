package org.g5tc.common

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.util.Log
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.core.content.ContextCompat
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/** In-app, offline QR scanning with explicit permission and a gallery fallback.
 * Only valid pairing payloads can be returned. No browser intent or token handling.
 */
class QrScannerActivity:ComponentActivity(){
    companion object { const val RESULT_PAYLOAD="g5tc_pairing_payload" }
    private lateinit var ui:BlueUi
    private lateinit var status:TextView
    private lateinit var previewHost:LinearLayout
    private lateinit var cameraButton:Button
    private lateinit var settingsButton:Button
    private var provider:ProcessCameraProvider?=null
    private var preview:Preview?=null
    private var analysis:ImageAnalysis?=null
    private var cameraStarted=false
    private var asked=false
    private var picking=false
    private val finished=AtomicBoolean(false)
    private val executor=Executors.newSingleThreadExecutor()
    private var lastInvalid=0L
    private val cameraPermission=registerForActivityResult(ActivityResultContracts.RequestPermission()){granted->
        if(granted)startCamera() else permissionMissing()
    }
    private val imagePicker=registerForActivityResult(ActivityResultContracts.OpenDocument()){uri->
        picking=false
        if(uri==null){if(hasPermission())startCamera();return@registerForActivityResult}
        status.text="QR-Code im Bild suchen…"
        executor.execute {
            try{
                val raw=decodeImage(uri)
                runOnUiThread{
                    if(isFinishing||isDestroyed)return@runOnUiThread
                    if(raw==null)status.text="Kein QR-Code im Bild erkannt. Wähle ein schärferes Bild."
                    else complete(raw)
                }
            }catch(e:Exception){
                Log.w("G5TC-QR","Image could not be decoded",e)
                runOnUiThread{if(!isFinishing&&!isDestroyed)status.text="Bild konnte nicht gelesen werden."}
            }
        }
    }
    override fun onCreate(savedInstanceState:Bundle?){
        super.onCreate(savedInstanceState)
        asked=savedInstanceState?.getBoolean("asked")?:false
        picking=savedInstanceState?.getBoolean("picking")?:false
        ui=BlueUi(this,true)
        val root=ui.root()
        ui.add(root,ui.brand("BLUEIT / SICHERE KOPPLUNG"),0)
        ui.add(root,ui.label("QR-Code scannen",28f,bold=true),6)
        ui.add(root,ui.label(if(intent.getBooleanExtra("pc",false))"Scanne den QR-Code im G5TC Agent auf deinem Laptop." else "Scanne den Code deines Routers. Die Verarbeitung bleibt auf diesem Gerät.",14f,ui.muted),6)
        previewHost=ui.column()
        ui.add(root,previewHost,18)
        status=ui.label("Kamerazugriff erforderlich.",14f,ui.muted)
        ui.add(root,status,14)
        cameraButton=ui.button("Kamera freigeben",true){askCamera()}
        settingsButton=ui.button("App-Berechtigungen öffnen"){
            try{startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,Uri.parse("package:"+packageName)))}
            catch(e:Exception){status.text="Öffne die App-Berechtigungen in den Android-Einstellungen."}
        }.apply{visibility=View.GONE}
        ui.add(root,cameraButton,14);ui.add(root,settingsButton,8)
        ui.add(root,ui.button("QR-Code aus Bild auswählen"){
            try{
                picking=true
                imagePicker.launch(arrayOf("image/*"))
            }catch(e:Exception){picking=false;status.text="Kein Bildwähler verfügbar."}
        },8)
        ui.add(root,ui.button("Abbrechen"){finish()},8)
    }
    override fun onResume(){
        super.onResume()
        if(finished.get()||picking)return
        if(hasPermission())startCamera()
        else if(!asked)askCamera() else permissionMissing()
    }
    override fun onSaveInstanceState(outState:Bundle){
        outState.putBoolean("asked",asked);outState.putBoolean("picking",picking)
        super.onSaveInstanceState(outState)
    }
    private fun hasPermission()=ContextCompat.checkSelfPermission(this,Manifest.permission.CAMERA)==PackageManager.PERMISSION_GRANTED
    private fun askCamera(){
        if(hasPermission()){startCamera();return}
        if(!packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)){
            status.text="Keine Kamera vorhanden. Verwende den Bildimport."
            return
        }
        asked=true
        try{cameraPermission.launch(Manifest.permission.CAMERA)}
        catch(e:Exception){permissionMissing()}
    }
    private fun permissionMissing(){
        status.text="Kamera nicht freigegeben. Du kannst sie erlauben oder einen QR-Code aus einem Bild öffnen."
        cameraButton.visibility=View.VISIBLE
        cameraButton.text="Kamera freigeben"
        settingsButton.visibility=View.VISIBLE
    }
    private fun startCamera(){
        if(cameraStarted||finished.get()||isDestroyed||isFinishing||!hasPermission())return
        cameraStarted=true
        cameraButton.visibility=View.GONE;settingsButton.visibility=View.GONE
        status.text="Kamera wird geöffnet…"
        try{
            val finder=PreviewView(this).apply{
                implementationMode=PreviewView.ImplementationMode.COMPATIBLE
                scaleType=PreviewView.ScaleType.FIT_CENTER
                setBackgroundColor(android.graphics.Color.BLACK)
            }
            previewHost.removeAllViews()
            previewHost.addView(finder,LinearLayout.LayoutParams(-1,ui.dp(300)))
            val future=ProcessCameraProvider.getInstance(this)
            future.addListener({
                if(isDestroyed||isFinishing||finished.get()||!hasPermission())return@addListener
                try{
                    val p=future.get();provider=p
                    val choice=when{
                        p.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA)->CameraSelector.DEFAULT_BACK_CAMERA
                        p.hasCamera(CameraSelector.DEFAULT_FRONT_CAMERA)->CameraSelector.DEFAULT_FRONT_CAMERA
                        else->error("Keine Kamera verfügbar")
                    }
                    val prev=Preview.Builder().build().also{it.setSurfaceProvider(finder.surfaceProvider)}
                    val analyzer=ImageAnalysis.Builder()
                        .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                        .build().also{it.setAnalyzer(executor){frame->analyze(frame)}}
                    preview=prev;analysis=analyzer
                    val camera=p.bindToLifecycle(this,choice,prev,analyzer)
                    camera.cameraInfo.cameraState.observe(this){state->
                        if(state.error!=null&&!finished.get())status.text="Kamera meldet einen Fehler. Bildimport bleibt möglich."
                    }
                    status.text="Halte den QR-Code vollständig in die Kamera."
                }catch(e:Exception){cameraError(e)}
                catch(e:LinkageError){cameraError(e)}
            },ContextCompat.getMainExecutor(this))
        }catch(e:Exception){cameraError(e)}
        catch(e:LinkageError){cameraError(e)}
    }
    private fun cameraError(e:Throwable){
        Log.e("G5TC-QR","Camera initialization failed",e)
        cameraStarted=false
        releaseCamera()
        previewHost.removeAllViews()
        status.text="Kamera konnte nicht gestartet werden. Versuche es erneut oder nutze den Bildimport."
        cameraButton.text="Kamera erneut starten";cameraButton.visibility=View.VISIBLE
    }
    private fun analyze(frame:ImageProxy){
        try{
            if(finished.get())return
            val y=frame.planes[0]
            val raw=QrDecoder.fromYuv(QrDecoder.luminance(y.buffer,frame.width,frame.height,y.rowStride,y.pixelStride),frame.width,frame.height)
            if(raw!=null)runOnUiThread{complete(raw)}
        }catch(e:Exception){/* A bad camera frame must not stop subsequent frames. */}
        finally{frame.close()}
    }
    private fun complete(raw:String){
        if(isFinishing||isDestroyed||finished.get())return
        try{
            if(intent.getBooleanExtra("pc",false)){
                require(raw.matches(Regex("G5L1[|][a-f0-9]{64}[|][a-f0-9]{64}[|][0-9.-]{1,15}")))
                val tail=raw.substringAfterLast('|')
                require(tail=="-"||TailnetIPv4.valid(tail))
            }else PairingPayload.parse(raw)
        }
        catch(_:IllegalArgumentException){
            val now=android.os.SystemClock.elapsedRealtime()
            if(now-lastInvalid>1500){status.text="Das ist kein gültiger G5TC-Kopplungscode.";lastInvalid=now}
            return
        }
        if(!finished.compareAndSet(false,true))return
        setResult(RESULT_OK,Intent().putExtra(RESULT_PAYLOAD,raw));finish()
    }
    private fun decodeImage(uri:Uri):String?{
        val bounds=BitmapFactory.Options().apply{inJustDecodeBounds=true}
        contentResolver.openInputStream(uri)?.use{BitmapFactory.decodeStream(it,null,bounds)}
        require(bounds.outWidth>0&&bounds.outHeight>0)
        var sample=1
        while(maxOf(bounds.outWidth,bounds.outHeight)/sample>2048)sample*=2
        val options=BitmapFactory.Options().apply{inSampleSize=sample;inPreferredConfig=android.graphics.Bitmap.Config.ARGB_8888}
        val bitmap=contentResolver.openInputStream(uri)?.use{BitmapFactory.decodeStream(it,null,options)}?:return null
        try{
            val pixels=IntArray(bitmap.width*bitmap.height)
            bitmap.getPixels(pixels,0,bitmap.width,0,0,bitmap.width,bitmap.height)
            return QrDecoder.fromRgb(pixels,bitmap.width,bitmap.height)
        }finally{bitmap.recycle()}
    }
    private fun releaseCamera(){
        try{
            analysis?.clearAnalyzer()
            val cases=listOfNotNull(preview,analysis).toTypedArray()
            if(cases.isNotEmpty())provider?.unbind(*cases)
        }catch(e:Exception){Log.w("G5TC-QR","Camera cleanup",e)}
        preview=null;analysis=null;provider=null
    }
    override fun onDestroy(){
        finished.set(true);releaseCamera();executor.shutdownNow();super.onDestroy()
    }
}
