import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// 手机本机的小服务（internal/phone）。它把请求加密转给电脑，这里只管和它说话。
final class Api: @unchecked Sendable {
    let base: URL
    private let cookie: String
    private let session: URLSession

    /// link 是 LinkComputer.open 给的网址，带着令牌。
    init?(link: String) {
        guard let c = URLComponents(string: link), let token = c.queryItems?.first(where: { $0.name == "token" })?.value,
              let host = c.host, let port = c.port, let u = URL(string: "http://\(host):\(port)") else { return nil }
        base = u
        cookie = "kkbots=" + token
        let conf = URLSessionConfiguration.ephemeral
        conf.timeoutIntervalForRequest = 60
        conf.httpShouldSetCookies = false
        conf.httpMaximumConnectionsPerHost = 8
        session = URLSession(configuration: conf)
    }

    struct Problem: LocalizedError, Equatable {
        var text: String
        var errorDescription: String? { text }
    }

    private struct Envelope<T: Decodable>: Decodable {
        var ok: Bool
        var data: T?
        var error: String?
    }
    private struct Nothing: Decodable {}

    func request(_ path: String) -> URLRequest {
        // 路径里可能已经有百分号编码，不能再编一遍。
        var r = URLRequest(url: URL(string: base.absoluteString + path) ?? base)
        r.setValue(cookie, forHTTPHeaderField: "Cookie")
        return r
    }

    private func send<T: Decodable>(_ method: String, _ body: [String: Any], as _: T.Type) async throws -> T? {
        var r = request("/api/" + method)
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, _) = try await load(r)
        let out: Envelope<T>
        do { out = try Clock.decoder.decode(Envelope<T>.self, from: data) } catch {
            throw Problem(text: "电脑回的内容看不懂，可能两边版本差太多")
        }
        if !out.ok { throw Problem(text: out.error ?? "没成") }
        return out.data
    }

    /// 要结果的。
    func call<T: Decodable>(_ method: String, _ body: [String: Any] = [:]) async throws -> T {
        guard let v = try await send(method, body, as: T.self) else { throw Problem(text: "电脑没有回内容") }
        return v
    }

    /// 只要做成就行的。
    func run(_ method: String, _ body: [String: Any] = [:]) async throws { _ = try await send(method, body, as: Nothing.self) }

    /// 附件、成果的内容。
    func file(_ path: String) async throws -> Data {
        let (data, code) = try await load(request(path))
        guard code == 200 else { throw Problem(text: "没拿到文件，看看电脑还连着没有") }
        return data
    }

    struct Link: Decodable, Sendable {
        var paired: Bool
        var name: String?
        var seen: Double?
        var home: Bool?
    }
    func link() async throws -> Link { try JSONDecoder().decode(Link.self, from: await load(request("/link/status")).0) }

    /// 断开重连，返回连上没有。
    func retry() async -> Bool {
        var r = request("/link/retry")
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = Data("{}".utf8)
        struct Ok: Decodable { var ok: Bool }
        guard let d = try? await load(r).0 else { return false }
        return (try? JSONDecoder().decode(Ok.self, from: d).ok) ?? false
    }

    func unpair() async {
        var r = request("/link/unpair")
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = Data("{}".utf8)
        _ = try? await load(r)
    }

    private func load(_ r: URLRequest) async throws -> (Data, Int) {
        try await withCheckedThrowingContinuation { done in
            session.dataTask(with: r) { data, res, _ in
                guard let data, let h = res as? HTTPURLResponse else {
                    return done.resume(throwing: Problem(text: "没连上电脑。它可能睡着了，或者和手机不在同一个网络"))
                }
                done.resume(returning: (data, h.statusCode))
            }.resume()
        }
    }
}

/// 一直开着的事件流。断了会说一声，由 Store 决定什么时候重连。
final class Feed: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    enum Say: Sendable {
        case open
        case event(Event)
        case closed
    }

    private var session: URLSession?
    private var left = Data()
    private let tell: @Sendable (Say) -> Void
    private var good = false

    init(_ r: URLRequest, tell: @escaping @Sendable (Say) -> Void) {
        self.tell = tell
        super.init()
        let conf = URLSessionConfiguration.ephemeral
        conf.timeoutIntervalForRequest = 60 // 电脑每 20 秒报一次平安
        conf.timeoutIntervalForResource = 7 * 86400
        conf.httpShouldSetCookies = false
        let q = OperationQueue()
        q.maxConcurrentOperationCount = 1
        session = URLSession(configuration: conf, delegate: self, delegateQueue: q)
        session?.dataTask(with: r).resume()
    }

    func stop() {
        session?.invalidateAndCancel()
        session = nil
    }

    func urlSession(_: URLSession, dataTask _: URLSessionDataTask, didReceive res: URLResponse, completionHandler ok: @escaping @Sendable (URLSession.ResponseDisposition) -> Void) {
        good = (res as? HTTPURLResponse)?.statusCode == 200
        if good { tell(.open) }
        ok(good ? .allow : .cancel)
    }

    func urlSession(_: URLSession, dataTask _: URLSessionDataTask, didReceive data: Data) {
        left.append(data)
        for e in Feed.take(&left) { tell(.event(e)) }
    }

    func urlSession(_ s: URLSession, task _: URLSessionTask, didCompleteWithError _: Error?) {
        tell(.closed)
        s.finishTasksAndInvalidate()
    }

    /// 从收到的字节里取出完整的事件，剩下半截的留着。
    static func take(_ left: inout Data) -> [Event] {
        var out: [Event] = []
        let gap = Data("\n\n".utf8), head = Data("data: ".utf8)
        while let r = left.range(of: gap) {
            let one = left.subdata(in: left.startIndex ..< r.lowerBound)
            left = left.subdata(in: r.upperBound ..< left.endIndex)
            guard one.starts(with: head) else { continue }
            if let e = try? Clock.decoder.decode(Event.self, from: one.dropFirst(head.count)) { out.append(e) }
        }
        return out
    }
}
