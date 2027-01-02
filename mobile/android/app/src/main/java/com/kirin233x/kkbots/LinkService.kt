package com.kirin233x.kkbots

import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat

/** 绑定之后一直挂着，锁屏也收得到「有事找你」。 */
class LinkService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val n = NotificationCompat.Builder(this, Hub.KEEP).setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.icon_back))
            .setContentTitle("连着电脑，有事会通知你").setOngoing(true).setSilent(true).build()
        try {
            ServiceCompat.startForeground(this, 1, n, if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING else 0)
        } catch (_: Exception) { // 系统这会儿不让在后台启动，下次打开应用再来
            stopSelf()
            return START_NOT_STICKY
        }
        val hub = Hub.of(this)
        if (!hub.link.paired()) {
            stopSelf()
            return START_NOT_STICKY
        }
        hub.link.listen()
        return START_STICKY
    }

    companion object {
        fun start(c: Context) {
            if (!Hub.of(c).link.paired()) return
            try {
                ContextCompat.startForegroundService(c, Intent(c, LinkService::class.java))
            } catch (_: Exception) {
            }
        }

        fun stop(c: Context) { c.stopService(Intent(c, LinkService::class.java)) }
    }
}

/** 手机重启、应用更新之后接着挂上。真正的启动在 Hub.onCreate 里。 */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) = LinkService.start(context)
}
