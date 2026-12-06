package org.g5tc.homeprotect

import android.app.Application
import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.LinkProperties
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequest
import androidx.work.PeriodicWorkRequest
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import org.g5tc.common.*
import java.util.concurrent.TimeUnit

/** Best-effort background presence. No permanent VPN, GPS or foreground service.
 * Android can delay WorkManager or stop the process. Opening the app always
 * performs the immediate authenticated visit.
 */
class ProtectApplication:Application(){
    override fun onCreate(){
        super.onCreate()
        try{
            val constraints=Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
            WorkManager.getInstance(this).enqueueUniquePeriodicWork("g5tc-roaming-periodic",
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequest.Builder(RoamWorker::class.java,15,TimeUnit.MINUTES)
                    .setConstraints(constraints).build())
            val cm=getSystemService(ConnectivityManager::class.java)
            cm.registerNetworkCallback(NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build(),
                object:ConnectivityManager.NetworkCallback(){
                    override fun onLinkPropertiesChanged(network:Network,properties:LinkProperties){
                        val req=OneTimeWorkRequest.Builder(RoamWorker::class.java)
                            .setInitialDelay(1,TimeUnit.SECONDS).setConstraints(constraints).build()
                        WorkManager.getInstance(this@ProtectApplication).enqueueUniqueWork(
                            "g5tc-roaming-visit",ExistingWorkPolicy.KEEP,req)
                    }
                })
        }catch(_:Exception){/* Foreground registration still works. */}
    }
}
class RoamWorker(context:Context,params:WorkerParameters):Worker(context,params){
    override fun doWork():Result{
        try{
            val local=Sites.local(applicationContext)
            val vault=Vault(applicationContext)
            if(!vault.hasIdentity())return Result.success()
            val pin=vault.fingerprint(local.site)?:return Result.success()
            val api=RouterApi(local,pin,vault.selfToken(local.site))
            val response=api.call("/v1/self")
            vault.learnPeer(local.site,response)
            // Visits never create a new opt-in. The verified token only binds
            // an existing global registration to the newly observed local MAC.
        }catch(_:Exception){/* Retry on next scheduled or foreground visit. */}
        return Result.success()
    }
}
