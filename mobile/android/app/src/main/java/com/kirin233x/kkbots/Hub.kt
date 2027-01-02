package com.kirin233x.kkbots

import android.Manifest
import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.kirin233x.kkbots.link.Computer
import com.kirin233x.kkbots.link.Events
import com.kirin233x.kkbots.link.Link
import java.util.concurrent.Executors

/** 整个应用只有一条和电脑的连接，界面和后台服务共用。 */
class Hub : Application(), Events {
    lateinit var link: Computer
        private set
    val work = Executors.newCachedThreadPool()
    private val main = Handler(Looper.getMainLooper())

    /** 界面正开着。开着时不弹通知，聊天里看得到。 */
    @Volatile var front = false
    var onGone: (() -> Unit)? = null

    override fun onCreate() {
        super.onCreate()
        link = Link.connect(filesDir.path, SafeVault(this), this)
        val m = getSystemService(NotificationManager::class.java)
        m.createNotificationChannel(NotificationChannel(NEED, "要你决定、出错了", NotificationManager.IMPORTANCE_HIGH))
        m.createNotificationChannel(NotificationChannel(DONE, "做完了", NotificationManager.IMPORTANCE_DEFAULT))
        m.createNotificationChannel(NotificationChannel(KEEP, "保持连接", NotificationManager.IMPORTANCE_MIN).apply { setShowBadge(false) })
        getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) { work.execute { link.moved() } }
        })
        LinkService.start(this)
    }

    override fun notify(id: Long, kind: String, title: String, body: String, chatID: String) {
        if (front) return
        if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val open = Intent(this, MainActivity::class.java).putExtra(CHAT, chatID).setAction("open$chatID")
        val n = NotificationCompat.Builder(this, if (kind == "done") DONE else NEED)
            .setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.icon_back))
            .setContentTitle(title).setContentText(body).setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setContentIntent(PendingIntent.getActivity(this, chatID.hashCode(), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .setAutoCancel(true).build()
        NotificationManagerCompat.from(this).notify(id.hashCode(), n)
    }

    override fun gone() {
        main.post {
            LinkService.stop(this)
            onGone?.invoke()
        }
    }

    companion object {
        const val NEED = "need"
        const val DONE = "done"
        const val KEEP = "keep"
        const val CHAT = "chat"
        fun of(c: Context) = c.applicationContext as Hub
    }
}
