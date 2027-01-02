// 连接库的样子，只给 scripts/check-ios.sh 查类型用。真的由 gomobile 从 mobile/link 生成。
import Foundation

@objc public protocol LinkVaultProtocol { func load() -> String; func save(_ text: String?) throws }
@objc public protocol LinkEventsProtocol { func gone(); func notify(_ id: Int64, kind: String?, title: String?, body: String?, chatID: String?) }
public final class LinkComputer: NSObject, @unchecked Sendable {
    public func open(_ error: NSErrorPointer) -> String { "" }
    public func pair(_ text: String?, name: String?, platform: String?) throws {}
    public func paired() -> Bool { false }
    public func moved() {}
    public func listen() {}
    public func quiet() {}
    public func setPush(_ token: String?, topic: String?) {}
}
public func LinkConnect(_ dir: String?, _ vault: (any LinkVaultProtocol)?, _ events: (any LinkEventsProtocol)?) -> LinkComputer? { nil }
