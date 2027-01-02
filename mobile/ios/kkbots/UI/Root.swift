import Link
import Observation
import SwiftUI
import UIKit
import UserNotifications

/// 最外面一层：还没绑定、连不上、正常用，三种样子。所有跳转和弹出也从这里走。
@MainActor
final class Root: UIViewController {
    static let shared = Root()
    let store = Store()
    let pairing = Pairing()
    private var nav: UINavigationController?
    private var shown: UIViewController?
    private var phase: Store.Phase?
    private var pending: (chat: String, card: Bool)? // 还没连上之前就要打开的会话
    private let toast = Toaster()

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .kkSheet
        Hub.shared.onGone = { [weak self] in
            self?.pairing.problem = "电脑那边断开了这台手机。想接着用就重新扫码。"
            self?.store.forget()
        }
        follow { [weak self] in
            guard let self else { return false }
            show(store.phase)
            return true
        }
        follow { [weak self] in
            guard let self else { return false }
            if let t = store.toast { toast.show(t, over: view.window) }
            return true
        }
        refresh()
    }

    // ---- 连接 ----

    /// 本机的小服务在后台会被系统收走，回来先保证它开着，再重新连。
    func refresh() {
        let link = Hub.shared.link!
        Hub.shared.work.async {
            var problem: NSError?
            let url = link.open(&problem)
            link.moved()
            link.listen()
            Task { @MainActor in
                guard let a = Api(link: url) else { return self.store.say("手机里的连接程序没起来，关掉应用重开试试") }
                await self.store.start(a)
            }
        }
    }

    private func show(_ p: Store.Phase) {
        guard p != phase, isViewLoaded else { return }
        let was = phase
        phase = p
        let next: UIViewController
        switch p {
        case .starting: next = UIHostingController(rootView: Color.sheet.ignoresSafeArea())
        case .unpaired: next = UIHostingController(rootView: PairView().environment(store).environment(pairing))
        case .lost: next = UIHostingController(rootView: LostView().environment(store))
        case .ready:
            let n = UINavigationController(rootViewController: HomeController(store))
            n.navigationBar.prefersLargeTitles = true
            nav = n
            next = n
        }
        if p != .ready { nav = nil; dismiss(animated: false) }
        let old = shown
        shown = next
        addChild(next)
        next.view.frame = view.bounds
        next.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        next.view.alpha = was == nil ? 1 : 0
        view.addSubview(next.view)
        next.didMove(toParent: self)
        UIView.animate(withDuration: was == nil ? 0 : 0.25) { next.view.alpha = 1 } completion: { _ in
            old?.willMove(toParent: nil)
            old?.view.removeFromSuperview()
            old?.removeFromParent()
        }
        if p == .ready, let x = pending { pending = nil; open(chat: x.chat, card: x.card) }
    }

    // ---- 去哪 ----

    private var top: UIViewController {
        var v: UIViewController = self
        while let n = v.presentedViewController, !n.isBeingDismissed { v = n }
        return v
    }

    /// 打开一个会话。message 是要看的那条，card 是直接到等他处理的卡片。
    func open(chat id: String, message: (id: String, seq: Int)? = nil, card: Bool = false) {
        guard !id.isEmpty else { return }
        guard let nav, store.phase == .ready else { pending = (id, card); return }
        guard store.chat(id) != nil else { return }
        var focus = message
        if card, let k = store.waiting.last(where: { $0.chatId == id }) { focus = (k.id, k.seq) }
        let go = { [self] in
            if let c = nav.topViewController as? ChatController, c.id == id { if let focus { c.focus(focus.id, seq: focus.seq) }; return }
            let c = ChatController(id, store: store, focus: focus)
            // 从一个会话换到另一个，返回还是回首页。
            if nav.viewControllers.count > 1 { nav.setViewControllers([nav.viewControllers[0], c], animated: true) } else { nav.pushViewController(c, animated: true) }
        }
        if presentedViewController != nil { dismiss(animated: true, completion: go) } else { go() }
    }

    func back() { nav?.popViewController(animated: true) }

    /// 从下面升起来的一页。half 先开一半，可以往上拉满。
    func sheet(_ v: some View, half: Bool = false) {
        let h = UIHostingController(rootView: v.environment(store).tint(Color.accentText))
        h.view.backgroundColor = .kkSheet
        if let s = h.sheetPresentationController {
            s.detents = half ? [.medium(), .large()] : [.large()]
            s.prefersGrabberVisible = true
            s.preferredCornerRadius = 24
        }
        top.present(h, animated: true)
    }

    func confirm(_ title: String, _ text: String, _ action: String, danger: Bool = false, _ go: @escaping @MainActor () async -> Void) {
        let a = UIAlertController(title: title, message: text, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "取消", style: .cancel))
        a.addAction(UIAlertAction(title: action, style: danger ? .destructive : .default) { _ in Task { await go() } })
        top.present(a, animated: true)
    }

    /// 写一行字：改名用。
    func prompt(_ title: String, _ hint: String, _ text: String, _ go: @escaping @MainActor (String) async -> Void) {
        let a = UIAlertController(title: title, message: nil, preferredStyle: .alert)
        a.addTextField { $0.placeholder = hint; $0.text = text; $0.clearButtonMode = .whileEditing }
        a.addAction(UIAlertAction(title: "取消", style: .cancel))
        a.addAction(UIAlertAction(title: "好", style: .default) { [weak a] _ in
            let t = a?.textFields?.first?.text?.trimmingCharacters(in: .whitespaces) ?? ""
            if !t.isEmpty { Task { await go(t) } }
        })
        top.present(a, animated: true)
    }

    /// 写一段话：回答、拒绝的原因、打回的意见。
    func write(_ w: WriteView) { sheet(w, half: true) }

    func browse(_ u: URL?) {
        guard let u, ["http", "https", "mailto"].contains(u.scheme) else { return }
        UIApplication.shared.open(u)
    }

    /// 把附件或成果交给系统的分享。
    func share(_ path: String, _ name: String) async {
        guard let d = try? await store.api?.file(path) else { return store.say("没拿到文件，看看电脑还连着没有") }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("share")
        try? FileManager.default.removeItem(at: dir)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let to = dir.appendingPathComponent((name as NSString).lastPathComponent)
        guard (try? d.write(to: to)) != nil else { return store.say("存不下来，手机可能满了") }
        let s = UIActivityViewController(activityItems: [to], applicationActivities: nil)
        s.popoverPresentationController?.sourceView = view
        top.present(s, animated: true)
    }

    // ---- 绑定 ----

    func scan() {
        let s = Scanner()
        s.found = { [weak self] in self?.pair($0) }
        top.present(s, animated: true)
    }

    /// 从别处点进来的链接要问一声：绑错电脑，看到的就是别人的内容。
    func ask(link: String) {
        guard link.hasPrefix("kkbots://pair"), let c = URLComponents(string: link) else { return }
        let name = c.queryItems?.first { $0.name == "n" }?.value ?? "电脑"
        DispatchQueue.main.async {
            self.confirm("绑定「\(name)」？", "只绑定你自己电脑上显示的二维码。" + (Hub.shared.link.paired() ? "现在绑着的那台会换掉。" : ""), "绑定") { self.pair(link) }
        }
    }

    func pair(_ text: String) {
        guard !pairing.busy else { return }
        pairing.busy = true
        pairing.problem = ""
        let link = Hub.shared.link!, name = UIDevice.current.name
        Hub.shared.work.async {
            var problem = ""
            do { try link.pair(text, name: name, platform: "ios") } catch { problem = error.localizedDescription }
            Task { @MainActor in
                self.pairing.busy = false
                self.pairing.problem = problem
                if !problem.isEmpty { return self.store.phase == .unpaired ? () : self.store.say(problem) }
                Buzz.good()
                self.store.forget() // 换了电脑，旧的都不要
                await self.store.connect()
                Hub.shared.work.async { link.listen() }
                _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])
                Hub.shared.enroll()
            }
        }
    }

    func unpair() async {
        await store.api?.unpair()
        pairing.problem = ""
        store.forget()
    }
}

@MainActor @Observable
final class Pairing {
    var busy = false
    var problem = ""
}

/// 顶上弹一下的提示，盖在所有页面上面。
@MainActor
private final class Toaster {
    private var now: UIView?
    private var id: UUID?

    func show(_ t: Store.Toast, over window: UIWindow?) {
        guard let window, t.id != id else { return }
        id = t.id
        now?.removeFromSuperview()
        let v = UIHostingConfiguration {
            HStack(spacing: 8) {
                Image(systemName: t.good ? "checkmark.circle.fill" : "info.circle.fill").foregroundStyle(t.good ? Color.good : .alert)
                Text(t.text).font(.subheadline).foregroundStyle(Color.ink).fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 16).padding(.vertical, 12)
            .background(Color.pop, in: .rect(cornerRadius: 18, style: .continuous))
            .shadow(color: .black.opacity(0.16), radius: 16, y: 6)
        }.margins(.all, 0).makeContentView()
        v.backgroundColor = .clear
        v.translatesAutoresizingMaskIntoConstraints = false
        window.addSubview(v)
        NSLayoutConstraint.activate([
            v.topAnchor.constraint(equalTo: window.safeAreaLayoutGuide.topAnchor, constant: 8),
            v.centerXAnchor.constraint(equalTo: window.centerXAnchor),
            v.widthAnchor.constraint(lessThanOrEqualTo: window.widthAnchor, constant: -32),
        ])
        now = v
        UIAccessibility.post(notification: .announcement, argument: t.text)
        v.alpha = 0
        v.transform = CGAffineTransform(translationX: 0, y: -24)
        UIView.animate(withDuration: 0.4, delay: 0, usingSpringWithDamping: 0.8, initialSpringVelocity: 0) { v.alpha = 1; v.transform = .identity }
        UIView.animate(withDuration: 0.25, delay: min(5, 2 + Double(t.text.count) * 0.08), options: []) { v.alpha = 0 } completion: { _ in v.removeFromSuperview() }
    }
}
