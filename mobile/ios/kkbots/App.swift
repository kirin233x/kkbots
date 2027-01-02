import Link
import Network
import UIKit
import UserNotifications

/// 整个应用只有一条和电脑的连接。
final class Hub: NSObject, LinkEventsProtocol {
    static let shared = Hub()
    private(set) var link: LinkComputer!
    let work = DispatchQueue(label: "link", attributes: .concurrent)
    private let paths = NWPathMonitor()
    var onGone: (() -> Void)?

    override private init() {
        super.init()
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("link")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        link = LinkConnect(dir.path, SafeVault(), self)
    }

    func watchNetwork() {
        var first = true
        paths.pathUpdateHandler = { [self] path in
            if !first, path.status == .satisfied { work.async { self.link.moved() } }
            first = false
        }
        paths.start(queue: DispatchQueue(label: "path"))
    }

    /// 允许了通知就去苹果那里登记，每次打开都要，编号会变。
    func enroll() {
        UNUserNotificationCenter.current().getNotificationSettings { s in
            guard s.authorizationStatus == .authorized else { return }
            DispatchQueue.main.async { UIApplication.shared.registerForRemoteNotifications() }
        }
    }

    func gone() { DispatchQueue.main.async { self.onGone?() } }

    /// 应用没在前台但还活着时用本机通知。电脑设好了苹果推送就不走这里。
    func notify(_ id: Int64, kind: String?, title: String?, body: String?, chatID: String?) {
        DispatchQueue.main.async {
            guard UIApplication.shared.applicationState != .active else { return }
            let c = UNMutableNotificationContent()
            c.title = title ?? ""
            c.body = body ?? ""
            c.sound = .default
            c.threadIdentifier = chatID ?? ""
            c.userInfo = ["chat": chatID ?? ""]
            if kind != "done" { c.interruptionLevel = .active }
            UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "\(id)", content: c, trigger: nil))
        }
    }
}

@main
final class AppDelegate: UIResponder, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_: UIApplication, didFinishLaunchingWithOptions _: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        Hub.shared.watchNetwork()
        Hub.shared.enroll()
        return true
    }

    // 苹果给了编号，报给电脑。没带推送权限装的应用走不到这里。
    func application(_: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken d: Data) {
        let token = d.map { String(format: "%02x", $0) }.joined()
        Hub.shared.work.async { Hub.shared.link.setPush(token, topic: Bundle.main.bundleIdentifier ?? "") }
    }

    func application(_: UIApplication, didFailToRegisterForRemoteNotificationsWithError e: Error) { print("没有锁屏推送：\(e.localizedDescription)") }

    // 正开着应用时不弹，聊天里看得到。
    func userNotificationCenter(_: UNUserNotificationCenter, willPresent _: UNNotification) async -> UNNotificationPresentationOptions { [] }

    func application(_: UIApplication, configurationForConnecting s: UISceneSession, options _: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let c = UISceneConfiguration(name: nil, sessionRole: s.role)
        c.delegateClass = SceneDelegate.self
        return c
    }

    // 点通知进来，直接到那个会话。
    func userNotificationCenter(_: UNUserNotificationCenter, didReceive r: UNNotificationResponse) async {
        let id = r.notification.request.content.userInfo["chat"] as? String ?? ""
        await MainActor.run {
            Root.shared.open(chat: id, card: true)
        }
    }
}

final class SceneDelegate: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?
    private var rest = UIBackgroundTaskIdentifier.invalid

    func scene(_ scene: UIScene, willConnectTo _: UISceneSession, options o: UIScene.ConnectionOptions) {
        guard let s = scene as? UIWindowScene else { return }
        let w = UIWindow(windowScene: s)
        w.tintColor = .kkAccentText
        w.rootViewController = Root.shared
        w.makeKeyAndVisible()
        window = w
        w.overrideUserInterfaceStyle = UIUserInterfaceStyle(rawValue: UserDefaults.standard.integer(forKey: "look")) ?? .unspecified
        if let u = o.urlContexts.first?.url { Root.shared.ask(link: u.absoluteString) }
    }

    func scene(_: UIScene, openURLContexts c: Set<UIOpenURLContext>) {
        if let u = c.first?.url { Root.shared.ask(link: u.absoluteString) }
    }

    // 第一次打开、从后台回来，都从这里连。
    func sceneWillEnterForeground(_: UIScene) { Root.shared.refresh() }
    func sceneDidBecomeActive(_: UIScene) { Root.shared.store.awake = true }

    // 刚切到后台时多撑一会儿，正好做完的那件还能通知到。
    func sceneDidEnterBackground(_: UIScene) {
        Root.shared.store.awake = false
        rest = UIApplication.shared.beginBackgroundTask { [weak self] in
            guard let self else { return }
            UIApplication.shared.endBackgroundTask(self.rest)
            self.rest = .invalid
        }
    }
}
