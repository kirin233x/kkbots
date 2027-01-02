package com.kirin233x.kkbots

import android.Manifest
import android.annotation.SuppressLint
import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.res.Configuration
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.os.VibrationEffect
import android.os.Vibrator
import android.provider.Settings
import android.view.HapticFeedbackConstants
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import androidx.activity.ComponentActivity
import androidx.activity.addCallback
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.content.FileProvider
import androidx.core.net.toUri
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

/** 一个铺满的网页视图，打开手机本机的小服务。界面在 frontend/，连接在 internal/phone/。 */
class MainActivity : ComponentActivity() {
    private val hub get() = Hub.of(this)
    private lateinit var frame: FrameLayout
    private lateinit var web: WebView
    private var base = ""
    private var open = "" // 点通知进来要打开的会话，页面好了再开
    private var picking: ValueCallback<Array<Uri>>? = null

    private val scan = registerForActivityResult(ScanContract()) { r -> r.contents?.let(::pair) }
    private val pick = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { list ->
        picking?.onReceiveValue(list.toTypedArray())
        picking = null
    }
    private val allow = registerForActivityResult(ActivityResultContracts.RequestPermission()) { background() }

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        enableEdgeToEdge()
        frame = FrameLayout(this)
        frame.setBackgroundColor(getColor(R.color.sheet))
        setContentView(frame)
        ViewCompat.setOnApplyWindowInsetsListener(frame) { v, i ->
            val s = i.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout() or WindowInsetsCompat.Type.ime())
            v.setPadding(s.left, s.top, s.right, s.bottom)
            WindowInsetsCompat.CONSUMED
        }
        build()
        onBackPressedDispatcher.addCallback(this) { if (web.canGoBack()) web.goBack() else moveTaskToBack(true) }
        hub.onGone = { web.loadUrl("$base/page/index.html?gone=1") }
        take(intent)
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun build() {
        web = WebView(this)
        web.setBackgroundColor(getColor(R.color.sheet))
        web.overScrollMode = WebView.OVER_SCROLL_NEVER
        web.isVerticalScrollBarEnabled = false
        web.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            textZoom = 100
        }
        WebView.setWebContentsDebuggingEnabled(applicationInfo.flags and android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE != 0)
        web.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                if (r.url.toString().startsWith("$base/")) return false
                if (r.isForMainFrame || r.hasGesture()) browse(r.url.toString())
                return r.isForMainFrame
            }

            override fun onPageFinished(v: WebView, url: String) = deliver()

            override fun onRenderProcessGone(v: WebView, d: RenderProcessGoneDetail): Boolean { // 内存不够被系统收走，重开一个
                frame.removeView(web)
                web.destroy()
                build()
                base = ""
                refresh()
                return true
            }
        }
        web.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(v: WebView, cb: ValueCallback<Array<Uri>>, p: FileChooserParams): Boolean {
                picking?.onReceiveValue(null)
                picking = cb
                pick.launch(arrayOf("*/*"))
                return true
            }
        }
        // 只给主页面：成果里的网页是 bot 写的，在别的来源的框里，拿不到这个。
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            WebViewCompat.addWebMessageListener(web, "kkNative", setOf("http://127.0.0.1")) { _, m, origin, main, _ ->
                if (main && origin.toString().startsWith("http://127.0.0.1")) m.data?.let { act(JSONObject(it)) }
            }
        }
        frame.addView(web, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
    }

    override fun onConfigurationChanged(c: Configuration) {
        super.onConfigurationChanged(c)
        // 系统切深浅色时，边上的底色跟着换。
        val back = createConfigurationContext(c).getColor(R.color.sheet)
        frame.setBackgroundColor(back)
        web.setBackgroundColor(back)
        enableEdgeToEdge()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        take(intent)
    }

    override fun onStart() {
        super.onStart()
        hub.front = true
        refresh()
    }

    override fun onStop() {
        super.onStop()
        hub.front = false
    }

    /** 本机的小服务可能在后台被系统收走了，回来先保证它开着。 */
    private fun refresh() = hub.work.execute {
        val url = hub.link.open()
        val now = url.substringBefore("/?")
        if (now != base) {
            base = now
            runOnUiThread { web.loadUrl(url) }
        }
        hub.link.moved()
        LinkService.start(this)
    }

    private fun take(i: Intent) {
        i.getStringExtra(Hub.CHAT)?.let { open = it; deliver() }
        val link = i.data?.toString() ?: return
        i.data = null
        if (!link.startsWith("kkbots://pair")) return
        // 从别处点进来的链接要问一声：绑错电脑，看到的就是别人给的界面。
        val name = link.toUri().getQueryParameter("n") ?: "电脑"
        AlertDialog.Builder(this).setTitle("绑定「$name」？").setMessage("只绑定你自己电脑上显示的二维码。" + if (hub.link.paired()) "现在绑着的那台会换掉。" else "")
            .setPositiveButton("绑定") { _, _ -> pair(link) }.setNegativeButton("取消", null).show()
    }

    private fun deliver() {
        if (open.isEmpty() || base.isEmpty()) return
        val id = JSONObject.quote(open)
        web.evaluateJavascript("window.kkOpen && document.querySelector('.home') ? (kkOpen($id), 1) : 0") { done ->
            if (done == "1") open = "" else web.postDelayed({ if (!isDestroyed) deliver() }, 300)
        }
    }

    private fun js(code: String) = runOnUiThread { web.evaluateJavascript(code, null) }

    private fun act(m: JSONObject) {
        when (m.optString("do")) {
            "scan" -> scan.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("对准电脑上的二维码").setBeepEnabled(false).setOrientationLocked(false))
            "pair" -> pair(m.optString("link"))
            "open" -> browse(m.optString("url"))
            "share" -> share(m.optString("url"), m.optString("name"))
            "buzz" -> web.performHapticFeedback(HapticFeedbackConstants.CONTEXT_CLICK)
            "notices" -> startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))
        }
    }

    private fun browse(url: String) {
        if (!url.startsWith("https://") && !url.startsWith("http://") && !url.startsWith("mailto:")) return
        try {
            startActivity(Intent(Intent.ACTION_VIEW, url.toUri()))
        } catch (_: ActivityNotFoundException) {
        }
    }

    private fun pair(text: String) {
        js("window.kkPairing && kkPairing()")
        hub.work.execute {
            val problem = try {
                hub.link.pair(text, Settings.Global.getString(contentResolver, Settings.Global.DEVICE_NAME) ?: Build.MODEL, "android")
                ""
            } catch (e: Exception) {
                e.message ?: "没绑上，再试一次"
            }
            runOnUiThread {
                if (problem.isNotEmpty() && web.url?.contains("/page/") != true && hub.link.paired()) {
                    AlertDialog.Builder(this).setMessage(problem).setPositiveButton("好", null).show()
                    return@runOnUiThread
                }
                web.evaluateJavascript("window.kkPaired ? (kkPaired(${JSONObject.quote(problem)}), 1) : 0") { if (it != "1") web.loadUrl("$base/") }
                if (problem.isEmpty()) {
                    LinkService.start(this)
                    if (Build.VERSION.SDK_INT >= 33) allow.launch(Manifest.permission.POST_NOTIFICATIONS) else background()
                }
            }
        }
    }

    /** 锁屏后系统会掐网络，要用户点一次允许。只在刚绑好时问。 */
    @SuppressLint("BatteryLife")
    private fun background() {
        if (getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)) return
        AlertDialog.Builder(this).setTitle("锁屏也要收到通知吗").setMessage("要的话，下一步选「允许」，让 kkbots 在后台连着电脑。有的手机还要在系统的应用设置里打开「自启动」。")
            .setPositiveButton("下一步") { _, _ ->
                try {
                    startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, "package:$packageName".toUri()))
                } catch (_: ActivityNotFoundException) {
                }
            }.setNegativeButton("不用", null).show()
    }

    private fun share(path: String, name: String) {
        if (!path.startsWith("/view/") && !path.startsWith("/files/")) return
        hub.work.execute {
            try {
                val dir = File(cacheDir, "share").apply { deleteRecursively(); mkdirs() }
                val file = File(dir, File(name).name.ifEmpty { "文件" })
                val c = URL(base + path).openConnection() as HttpURLConnection
                c.setRequestProperty("Cookie", CookieManager.getInstance().getCookie(base) ?: "")
                c.inputStream.use { from -> file.outputStream().use { from.copyTo(it) } }
                val uri = FileProvider.getUriForFile(this, "$packageName.files", file)
                val send = Intent(Intent.ACTION_SEND).setType(contentResolver.getType(uri) ?: "*/*").putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                runOnUiThread { startActivity(Intent.createChooser(send, null)) }
            } catch (_: Exception) {
                js("alert('没拿到文件，看看电脑还连着没有')")
            }
        }
    }

    override fun onDestroy() {
        hub.onGone = null
        web.destroy()
        super.onDestroy()
    }
}
