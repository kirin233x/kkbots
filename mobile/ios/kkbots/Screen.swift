import Link
import UIKit
import UserNotifications
import WebKit

/// 一个铺满的网页视图，打开手机本机的小服务。界面在 frontend/，连接在 internal/phone/。
final class Screen: UIViewController, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler, UIScrollViewDelegate {
    static weak var current: Screen?
    static var pending = "" // 页面建好之前就要打开的会话
    private var web: WKWebView!
    private var base = ""
    private var chat = "" // 点通知进来要打开的会话，页面好了再开

    override func viewDidLoad() {
        super.viewDidLoad()
        Screen.current = self
        chat = Screen.pending
        Screen.pending = ""
        view.backgroundColor = UIColor(named: "Sheet")
        let conf = WKWebViewConfiguration()
        conf.userContentController.add(Weak(self), name: "kk")
        conf.allowsInlineMediaPlayback = true
        #if DEBUG
        Probe.install(conf.userContentController)
        #endif
        web = WKWebView(frame: .zero, configuration: conf)
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsBackForwardNavigationGestures = false // 返回手势在页面里做，跟手；系统的会和页面的动画叠着播两遍
        web.allowsLinkPreview = false
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.backgroundColor = .clear
        web.scrollView.isScrollEnabled = false // 滚动的是里面的列表
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.scrollView.delegate = self
        #if DEBUG
        web.isInspectable = true
        #endif
        web.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(web)
        NSLayoutConstraint.activate([
            web.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            web.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor),
            web.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor),
            web.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor),
        ])
        ownKeyboard()
        Hub.shared.onGone = { [weak self] in
            guard let self, let u = URL(string: self.base + "/page/index.html?gone=1") else { return }
            self.web.load(URLRequest(url: u))
        }
        refresh()
    }

    // ---- 键盘 ----

    /// 键盘起落由页面自己让位（frontend/js/phone.js 的 kkKeyboard），和键盘一起走。
    /// 网页视图自带的那套会再推一次页面，两边叠着就是抖，所以停掉它。
    private func ownKeyboard() {
        let center = NotificationCenter.default
        for n in [UIResponder.keyboardWillShowNotification, UIResponder.keyboardDidShowNotification, UIResponder.keyboardWillHideNotification, UIResponder.keyboardDidHideNotification,
                  UIResponder.keyboardWillChangeFrameNotification, UIResponder.keyboardDidChangeFrameNotification] {
            center.removeObserver(web as Any, name: n, object: nil)
        }
        center.addObserver(self, selector: #selector(keyboard), name: UIResponder.keyboardWillChangeFrameNotification, object: nil)
        dropAccessory()
    }

    @objc private func keyboard(_ n: Notification) {
        guard let end = n.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect, presentedViewController == nil else { return }
        let seconds = n.userInfo?[UIResponder.keyboardAnimationDurationUserInfoKey] as? Double ?? 0.25
        let bottom = web.convert(web.bounds, to: nil).maxY
        let covered = max(0, bottom - end.minY)
        web.evaluateJavaScript("window.kkKeyboard && kkKeyboard(\(Int(covered.rounded())), \(Int(seconds * 1000)))")
    }

    // 聚焦输入框时系统会把整页往上推，页面已经让过位了，推回去。
    func scrollViewDidScroll(_ s: UIScrollView) { if s.contentOffset != .zero { s.contentOffset = .zero } }

    /// 去掉键盘上面那条「上一个、下一个、完成」，聊天用不着，还占地方。
    private func dropAccessory() {
        guard let target = web.scrollView.subviews.first(where: { NSStringFromClass(type(of: $0)).hasPrefix("WKContent") }), let old = object_getClass(target) else { return }
        let name = "KK_" + NSStringFromClass(old)
        var new: AnyClass? = NSClassFromString(name)
        if new == nil, let made = objc_allocateClassPair(old, name, 0) {
            let none: @convention(block) (AnyObject) -> AnyObject? = { _ in nil }
            class_addMethod(made, #selector(getter: UIResponder.inputAccessoryView), imp_implementationWithBlock(none), "@@:")
            objc_registerClassPair(made)
            new = made
        }
        if let new { object_setClass(target, new) }
    }

    /// 本机的小服务在后台会被系统收走，回来先保证它开着。
    func refresh() {
        Hub.shared.work.async {
            var problem: NSError?
            let url = Hub.shared.link.open(&problem)
            let now = url.components(separatedBy: "/?")[0]
            DispatchQueue.main.async {
                if now != self.base, let u = URL(string: url) {
                    self.base = now
                    self.web.load(URLRequest(url: u))
                }
            }
            Hub.shared.link.moved()
            Hub.shared.link.listen()
        }
    }

    func open(chat id: String) {
        chat = id
        deliver()
    }

    private func deliver() {
        guard !chat.isEmpty, !base.isEmpty else { return }
        web.evaluateJavaScript("window.kkOpen && document.querySelector('.home') ? (kkOpen(\(quote(chat))), 1) : 0") { [weak self] done, _ in
            guard let self else { return }
            if done as? Int == 1 { self.chat = "" } else { DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { self.deliver() } }
        }
    }

    private func quote(_ s: String) -> String {
        let d = try? JSONSerialization.data(withJSONObject: s, options: .fragmentsAllowed)
        return String(decoding: d ?? Data("\"\"".utf8), as: UTF8.self)
    }

    // ---- 页面要手机做的事 ----

    func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage) {
        // 只听主页面的：成果里的网页是 bot 写的，不能让它用这些。
        guard m.frameInfo.isMainFrame, m.frameInfo.securityOrigin.host == "127.0.0.1",
              let text = m.body as? String, let o = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any] else { return }
        switch o["do"] as? String {
        case "scan":
            let s = Scanner()
            s.found = { [weak self] in self?.pair($0) }
            present(s, animated: true)
        case "pair": pair(o["link"] as? String ?? "")
        case "open": browse(URL(string: o["url"] as? String ?? ""))
        case "share": share(o["url"] as? String ?? "", o["name"] as? String ?? "文件")
        case "buzz": UIImpactFeedbackGenerator(style: .light).impactOccurred()
        case "notices":
            if let u = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(u) }
        default: break
        }
    }

    private func browse(_ u: URL?) {
        guard let u, ["http", "https", "mailto"].contains(u.scheme) else { return }
        UIApplication.shared.open(u)
    }

    /// 从别处点进来的链接要问一声：绑错电脑，看到的就是别人给的界面。
    func ask(link: String) {
        guard link.hasPrefix("kkbots://pair"), let c = URLComponents(string: link) else { return }
        let name = c.queryItems?.first { $0.name == "n" }?.value ?? "电脑"
        let a = UIAlertController(title: "绑定「\(name)」？", message: "只绑定你自己电脑上显示的二维码。" + (Hub.shared.link.paired() ? "现在绑着的那台会换掉。" : ""), preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "取消", style: .cancel))
        a.addAction(UIAlertAction(title: "绑定", style: .default) { [weak self] _ in self?.pair(link) })
        DispatchQueue.main.async { self.present(a, animated: true) }
    }

    private func pair(_ text: String) {
        web.evaluateJavaScript("window.kkPairing && kkPairing()")
        let name = UIDevice.current.name
        Hub.shared.work.async {
            var problem = ""
            do { try Hub.shared.link.pair(text, name: name, platform: "ios") } catch { problem = error.localizedDescription }
            DispatchQueue.main.async {
                if !problem.isEmpty, Hub.shared.link.paired(), !(self.web.url?.path.hasPrefix("/page/") ?? false) {
                    self.tell(problem)
                    return
                }
                self.web.evaluateJavaScript("window.kkPaired ? (kkPaired(\(self.quote(problem))), 1) : 0") { done, _ in
                    if done as? Int != 1, let u = URL(string: self.base + "/") { self.web.load(URLRequest(url: u)) }
                }
                if problem.isEmpty {
                    Hub.shared.link.listen()
                    UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in Hub.shared.enroll() }
                }
            }
        }
    }

    private func tell(_ text: String) {
        let a = UIAlertController(title: nil, message: text, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "好", style: .default))
        present(a, animated: true)
    }

    private func share(_ path: String, _ name: String) {
        guard path.hasPrefix("/view/") || path.hasPrefix("/files/"), let u = URL(string: base + path) else { return }
        web.configuration.websiteDataStore.httpCookieStore.getAllCookies { [weak self] all in
            var r = URLRequest(url: u)
            r.allHTTPHeaderFields = HTTPCookie.requestHeaderFields(with: all.filter { $0.domain == "127.0.0.1" })
            URLSession.shared.downloadTask(with: r) { at, res, _ in
                let dir = FileManager.default.temporaryDirectory.appendingPathComponent("share")
                try? FileManager.default.removeItem(at: dir)
                try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
                let to = dir.appendingPathComponent((name as NSString).lastPathComponent)
                let ok = at != nil && (res as? HTTPURLResponse)?.statusCode == 200 && (try? FileManager.default.moveItem(at: at!, to: to)) != nil
                DispatchQueue.main.async {
                    guard let self else { return }
                    if !ok { self.tell("没拿到文件，看看电脑还连着没有"); return }
                    let s = UIActivityViewController(activityItems: [to], applicationActivities: nil)
                    s.popoverPresentationController?.sourceView = self.view
                    (self.presentedViewController ?? self).present(s, animated: true)
                }
            }.resume()
        }
    }

    // ---- 网页视图 ----

    func webView(_: WKWebView, decidePolicyFor a: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let u = a.request.url else { return .cancel }
        if u.absoluteString.hasPrefix(base + "/") || u.scheme == "about" || u.scheme == "blob" { return .allow }
        if a.targetFrame?.isMainFrame ?? true {
            browse(u)
            return .cancel
        }
        return .allow
    }

    func webView(_: WKWebView, didFinish _: WKNavigation!) { deliver() }

    // 内存不够被系统收走，重开。
    func webViewWebContentProcessDidTerminate(_: WKWebView) {
        base = ""
        refresh()
    }
}

/// WKUserContentController 会一直抓着处理者，隔一层免得页面放不掉。
private final class Weak: NSObject, WKScriptMessageHandler {
    weak var to: Screen?
    init(_ to: Screen) { self.to = to }
    func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) { to?.userContentController(c, didReceive: m) }
}
