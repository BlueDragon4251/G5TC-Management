package org.g5tc.master

import android.app.*
import android.app.job.*
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper

class EventJob:JobService(){
    companion object{
        private const val JOB=94450
        private const val CHANNEL="house_events"
        fun enabled(c:Context)=c.getSystemService(JobScheduler::class.java).getPendingJob(JOB)!=null
        fun schedule(c:Context,on:Boolean):Boolean{
            val scheduler=c.getSystemService(JobScheduler::class.java)
            if(!on){scheduler.cancel(JOB);return true}
            val nm=c.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL,"Router-Ereignisse",NotificationManager.IMPORTANCE_DEFAULT))
            if(!nm.areNotificationsEnabled()||nm.getNotificationChannel(CHANNEL)?.importance==NotificationManager.IMPORTANCE_NONE)return false
            val job=JobInfo.Builder(JOB,ComponentName(c,EventJob::class.java))
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setPersisted(true).setPeriodic(15*60*1000L).build()
            return scheduler.schedule(job)==JobScheduler.RESULT_SUCCESS
        }
    }
    private var running:Thread?=null
    override fun onStartJob(params:JobParameters):Boolean{
        val thread=Thread{
            try{
                val client=Operations(this)
                val prefs=getSharedPreferences("alerts",MODE_PRIVATE)
                for(h in listOf("1","2")){
                    if(Thread.currentThread().isInterrupted)break
                    runCatching{
                        val status=client.status(h)
                        if(Thread.currentThread().isInterrupted||!enabled(this))return@runCatching
                        val info=status.optJSONObject("Info")
                        if(info!=null&&info.has("Offset")){
                            val delta=info.getLong("Offset")
                            val clockId=JOB+10+h.toInt()
                            val nm=getSystemService(NotificationManager::class.java)
                            val flag="clock-"+h
                            if(RouterClock.warning(delta)){
                                if(!prefs.getBoolean(flag,false)){
                                    val intent=Intent(this,OpsActivity::class.java).putExtra("history",h)
                                    val open=PendingIntent.getActivity(this,clockId,intent,PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
                                    val warning=Notification.Builder(this,CHANNEL).setSmallIcon(R.drawable.ic_shield)
                                        .setContentTitle("Haus $h · Zeitabweichung")
                                        .setContentText(RouterClock.label(delta)+" gegenüber dem Handy")
                                        .setVisibility(Notification.VISIBILITY_PRIVATE).setAutoCancel(true).setContentIntent(open).build()
                                    nm.notify(clockId,warning)
                                    prefs.edit().putBoolean(flag,true).apply()
                                }
                            }else if(prefs.getBoolean(flag,false)){
                                nm.cancel(clockId)
                                prefs.edit().remove(flag).apply()
                            }
                        }
                        val rows=status.optJSONArray("Events")?:return@runCatching
                        if(rows.length()==0)return@runCatching
                        val last=rows.getJSONObject(rows.length()-1)
                        if(info?.optJSONArray("Resolved")?.optBoolean(rows.length()-1)==true)return@runCatching
                        val key=last.getLong("At").toString()+"-"+last.getString("Message").hashCode()
                        if(prefs.getString(h,null)==key||Thread.currentThread().isInterrupted||!enabled(this))return@runCatching
                        val intent=Intent(this,OpsActivity::class.java).putExtra("history",h)
                        val pi=PendingIntent.getActivity(this,h.toInt(),intent,PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
                        val notification=Notification.Builder(this,CHANNEL).setSmallIcon(R.drawable.ic_shield)
                            .setContentTitle("G5TC · Haus $h").setContentText(last.getString("Message"))
                            .setVisibility(Notification.VISIBILITY_PRIVATE).setAutoCancel(true).setContentIntent(pi).build()
                        getSystemService(NotificationManager::class.java).notify(JOB+h.toInt(),notification)
                        prefs.edit().putString(h,key).apply()
                    }
                }
            }finally{
                val self=Thread.currentThread()
                Handler(Looper.getMainLooper()).post{if(running===self){running=null;jobFinished(params,false)}}
            }
        }
        running=thread
        thread.start()
        return true
    }
    override fun onStopJob(params:JobParameters):Boolean{
        running?.interrupt()
        running=null
        return false
    }
}
