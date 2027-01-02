import Foundation
import Observation

/// 状态变了就再跑一遍。读到了什么就盯着什么，body 返回 false 就不再盯。
@MainActor
func follow(_ body: @escaping @MainActor () -> Bool) {
    final class On: @unchecked Sendable { var yes = true }
    let on = On()
    withObservationTracking { on.yes = body() } onChange: { Task { @MainActor in if on.yes { follow(body) } } }
}

/// 手机上的全部状态。所有数据以电脑推来的为准，这里只缓存和记自己的选择。
@MainActor @Observable
final class Store {
    enum Phase: Equatable { case starting, unpaired, lost, ready }

    struct Reply: Equatable { var id: String; var who: String; var text: String; var picked: String }

    /// 还没发出去的附件。
    struct Tray: Identifiable, Equatable {
        var id = UUID()
        var name: String
        var size: Int
        var file: Attachment? // 传好了才有
    }

    /// 看改动时写在某一行上的意见。
    struct Note: Identifiable, Equatable {
        var id = UUID()
        var key: String
        var path: String
        var old: Bool // 改前的行号
        var line: Int
        var code: String
        var text: String
        var at: String { (old ? "改前" : "") + "第 \(line) 行" }
    }

    struct Toast: Equatable { var id = UUID(); var text: String; var good: Bool }

    private(set) var phase = Phase.starting
    private(set) var state: Snapshot?
    private(set) var messages: [String: [Message]] = [:]
    private(set) var more: [String: Bool] = [:]
    private(set) var streams: [String: Stream] = [:]
    private(set) var online = true
    private(set) var late = false // 断了有一会儿了，可以说了
    var toast: Toast?
    var replies: [String: Reply] = [:]
    var trays: [String: [Tray]] = [:]
    var notes: [String: [Note]] = [:] // 任务 → 还没发出去的逐行意见
    private(set) var drafts: [String: String] = UserDefaults.standard.dictionary(forKey: "drafts") as? [String: String] ?? [:]
    private(set) var computer = ""
    private(set) var atHome = true
    private(set) var seen: Date?

    /// 正开着的会话，新消息算看过了。
    @ObservationIgnored var open: String? { didSet { markRead() } }
    /// 应用在眼前。在后台时来的消息不算看过。
    @ObservationIgnored var awake = true { didSet { markRead() } }
    @ObservationIgnored private(set) var api: Api?
    @ObservationIgnored private var feed: Feed?
    @ObservationIgnored private var turn = 0 // 每次重连加一，旧连接晚到的话不理
    @ObservationIgnored private var catching: Task<Void, Never>?
    @ObservationIgnored private var lateTimer: Task<Void, Never>?
    @ObservationIgnored private var failed = 0

    // ---- 连接 ----

    /// 开始，或者本机的小服务换了网址。
    /// 从后台回来也走这里：旧连接多半已经死了，重开一条。
    func start(_ a: Api) async {
        if api?.base != a.base { api = a }
        await connect()
    }

    func connect() async {
        guard let api else { return }
        turn += 1
        let me = turn
        feed?.stop()
        feed = nil
        guard let link = try? await api.link() else { return lose(me) }
        computer = link.name ?? ""
        atHome = link.home ?? true
        seen = link.seen.flatMap { $0 > 0 ? Date(timeIntervalSince1970: $0 / 1000) : nil }
        guard link.paired else { return forget() }
        do {
            let h: Hello = try await api.call("state")
            guard me == turn else { return }
            apply(h)
        } catch {
            return lose(me)
        }
        failed = 0
        setOnline(true)
        phase = .ready
        feed = Feed(api.request("/api/events")) { [weak self] say in
            Task { @MainActor in self?.hear(say, me) }
        }
    }

    private func lose(_ me: Int) {
        guard me == turn else { return }
        setOnline(false)
        if state == nil { phase = .lost }
        failed += 1
        let wait = min(15, 1 + failed * 2)
        Task {
            // 连不上时问一声是不是电脑那边不要这台手机了。
            try? await Task.sleep(for: .seconds(wait))
            if me == turn { await connect() }
        }
    }

    private func hear(_ say: Feed.Say, _ me: Int) {
        guard me == turn else { return }
        switch say {
        case .open:
            // 连上的这一刻和刚才取状态之间可能漏了几条。
            Task { if let h: Hello = try? await api?.call("state"), me == turn { apply(h) } }
        case let .event(e): apply(e)
        case .closed: lose(me)
        }
    }

    private func setOnline(_ on: Bool) {
        if online != on { online = on }
        lateTimer?.cancel()
        if on { late = false; return }
        guard !late else { return }
        // 从后台回来总会断一下，马上就好的不说。
        lateTimer = Task {
            try? await Task.sleep(for: .seconds(2.5))
            if !Task.isCancelled, !online { late = true }
        }
    }

    /// 电脑不认这台手机了，或者自己断开的。
    func forget() {
        turn += 1
        feed?.stop()
        feed = nil
        state = nil
        messages = [:]
        streams = [:]
        phase = .unpaired
    }

    // ---- 收到的 ----

    private func apply(_ h: Hello) {
        apply(h.state)
        streams = Dictionary(h.streams.map { ($0.runId, $0) }, uniquingKeysWith: { _, b in b })
        catchUp()
    }

    func apply(_ e: Event) {
        if let s = e.state { apply(s) }
        if let m = e.message, messages[m.chatId] != nil {
            upsert([m], in: m.chatId)
            if m.chatId == open { markRead() }
        }
        if let s = e.stream { streams[s.runId] = s }
    }

    private func apply(_ s: Snapshot) {
        for c in s.chats where c.clearedSeq > 0 && c.clearedSeq != chat(c.id)?.clearedSeq {
            messages[c.id]?.removeAll { $0.seq <= c.clearedSeq }
            more[c.id] = nil
        }
        if s != state { state = s }
        let running = Set(s.runs.filter { $0.status == "running" }.map(\.id))
        for k in streams.keys where !running.contains(k) { streams[k] = nil }
        let here = Set(s.chats.map(\.id))
        for k in messages.keys where !here.contains(k) { messages[k] = nil }
        markRead()
    }

    private func upsert(_ new: [Message], in chat: String) {
        var list = messages[chat] ?? []
        for m in new {
            if let i = list.lastIndex(where: { $0.id == m.id }) { list[i] = m } else { list.append(m) }
        }
        list.sort { $0.seq < $1.seq }
        if list != messages[chat] { messages[chat] = list }
    }

    /// 先补眼前的，再把最近聊过的取好，点开就有。
    private func catchUp() {
        catching?.cancel()
        catching = Task {
            if let open { await load(open) }
            let recent = (state?.chats ?? []).sorted { ($0.lastAt ?? .distantPast) > ($1.lastAt ?? .distantPast) }.prefix(8)
            for c in recent where c.id != open && c.lastSeq > 0 {
                if Task.isCancelled { return }
                await load(c.id)
            }
        }
    }

    func load(_ chat: String) async {
        guard let api, let page: [Message] = try? await api.call("messages", ["chatId": chat]) else { return }
        // 断线后重拉的一页和缓存接不上时，丢掉旧的。
        if let old = messages[chat]?.last, let first = page.first, first.seq > old.seq { messages[chat] = [] }
        upsert(page, in: chat)
        if messages[chat] == nil { messages[chat] = [] }
        if more[chat] != false { more[chat] = page.count >= 60 }
    }

    func loadEarlier(_ chat: String) async {
        guard let api, more[chat] == true, let first = messages[chat]?.first else { return }
        more[chat] = nil // 正在取，别再要一次
        guard let page: [Message] = try? await api.call("messages", ["chatId": chat, "before": first.seq]) else { more[chat] = true; return }
        upsert(page, in: chat)
        more[chat] = page.count >= 60
    }

    /// 要看很早的一条时，把中间的都取来。
    func reach(_ chat: String, seq: Int) async {
        if messages[chat] == nil { await load(chat) }
        guard let first = messages[chat]?.first, first.seq > seq, seq > 0, let list: [Message] = try? await api?.call("since", ["chatId": chat, "before": seq]) else { return }
        upsert(list, in: chat)
        more[chat] = true
    }

    private func markRead() {
        guard awake, let id = open, let c = chat(id), c.lastSeq > c.readSeq, let api else { return }
        Task { try? await api.run("read", ["chatId": id]) }
    }

    // ---- 查 ----

    func bot(_ id: String) -> Bot? { state?.bots.first { $0.id == id } }
    func chat(_ id: String) -> Chat? { state?.chats.first { $0.id == id } }
    func job(_ id: String) -> Job? { state?.tasks.first { $0.id == id } }
    func name(_ id: String) -> String {
        id == "user" ? state?.settings.userName ?? "我" : id == "system" ? "系统" : bot(id)?.name ?? (id.hasPrefix("b") && id.count > 6 ? "已删除的 bot" : id)
    }

    func chatName(_ id: String) -> String { chat(id)?.name ?? "" }

    /// 话题要带上它属于谁。
    func title(_ c: Chat) -> String { chat(c.parent).map { $0.name + " · " + c.name } ?? c.name }

    /// 等用户处理的。建议看不看都行，不算。
    var waiting: [Pending] { state?.cards.filter { $0.kind != "idea" } ?? [] }

    struct Shelf: Identifiable, Equatable { var id: String; var name: String; var chats: [Chat] }

    /// 首页从上到下的顺序：置顶、群、私聊，然后是文件夹。话题跟在它的会话后面，最多三个。
    var shelves: [Shelf] {
        guard let s = state else { return [] }
        let roots = s.chats.filter { $0.parent.isEmpty }, folders = Set(s.folders.map(\.id))
        func topics(_ c: Chat) -> [Chat] { Array(s.chats.filter { $0.parent == c.id }.sorted { ($0.lastAt ?? .distantPast) > ($1.lastAt ?? .distantPast) }.prefix(3)) }
        func full(_ l: [Chat]) -> [Chat] { l.flatMap { [$0] + topics($0) } }
        let pinned = roots.filter { $0.pinned.real != nil }.sorted { ($0.pinned ?? .distantPast) < ($1.pinned ?? .distantPast) }
        let loose = roots.filter { $0.pinned.real == nil && !folders.contains($0.folder) }
        let main = pinned + loose.filter(\.isGroup) + loose.filter { !$0.isGroup }
        return [Shelf(id: "", name: "", chats: full(main))] + s.folders.map { f in Shelf(id: f.id, name: f.name, chats: full(roots.filter { $0.pinned.real == nil && $0.folder == f.id })) }.filter { !$0.chats.isEmpty }
    }

    func rows(_ chat: Chat) -> [Row] {
        guard let s = state else { return [] }
        return Rows.build(messages[chat.id] ?? [], chat: chat, in: s, streams: streams)
    }

    func status(_ t: Job) -> JobState { state.map { Status.of(t, in: $0, streams: streams) } ?? JobState(key: "", tone: .plain, text: "") }

    func activity(_ c: Chat) -> Activity { state.map { Activity.of(c, in: $0, streams: streams, messages: messages[c.id] ?? []) } ?? Activity() }

    /// bot 现在什么样：idle、think、work、wait、sleep。
    func mood(_ id: String, in chat: String? = nil) -> String {
        guard let s = state else { return "idle" }
        let mine = s.runs.filter { $0.botId == id && (chat == nil || $0.chatId == chat) }
        let now = mine.filter { $0.status == "running" }
        if now.contains(where: { r in s.cards.contains { $0.runId == r.id && $0.kind == "permission" } }) { return "wait" }
        if now.isEmpty { return mine.isEmpty ? "idle" : "sleep" }
        return now.contains { !($0.activity.isEmpty && (streams[$0.id]?.activity ?? "").isEmpty && (streams[$0.id]?.text ?? "").isEmpty) } ? "work" : "think"
    }

    // ---- 做 ----

    func say(_ text: String, good: Bool = false) { toast = Toast(text: text, good: good) }

    /// 让电脑做一件事。没成时说明原因，返回 false。
    @discardableResult
    func act(_ method: String, _ body: [String: Any] = [:]) async -> Bool {
        do { try await api?.run(method, body); return api != nil } catch { say(error.localizedDescription); return false }
    }

    func get<T: Decodable & Sendable>(_ method: String, _ body: [String: Any] = [:]) async -> T? {
        do { return try await api?.call(method, body) } catch { say(error.localizedDescription); return nil }
    }

    /// 打回。逐行意见带上原文，行号对不上时 bot 也找得到。
    func reject(_ t: Job, _ text: String) async -> Bool {
        let list = (notes[t.id] ?? []).enumerated().map { i, n in "\(i + 1). \(n.path) \(n.at)\n   > \(n.code)\n   " + n.text.replacingOccurrences(of: "\n", with: "\n   ") }
        let all = [text, list.isEmpty ? "" : "逐行意见（逐条改，做完逐条说明）：\n" + list.joined(separator: "\n")].filter { !$0.isEmpty }.joined(separator: "\n\n")
        guard await act("rejectTask", ["id": t.id, "text": all]) else { return false }
        notes[t.id] = nil
        return true
    }

    func setDraft(_ text: String, for chat: String) {
        guard drafts[chat] ?? "" != text else { return }
        drafts[chat] = text.isEmpty ? nil : text
        UserDefaults.standard.set(drafts, forKey: "drafts")
    }

    /// 发一条。没发出去就把字、附件、引用都还回来。
    func send(_ chat: String) async {
        let text = (drafts[chat] ?? "").trimmingCharacters(in: .whitespacesAndNewlines), files = trays[chat] ?? [], reply = replies[chat]
        guard !text.isEmpty || !files.isEmpty, files.allSatisfy({ $0.file != nil }) else { return }
        setDraft("", for: chat)
        trays[chat] = nil
        replies[chat] = nil
        let ok = await act("send", ["chatId": chat, "text": text, "files": files.compactMap { $0.file?.id }, "id": reply?.id ?? "", "detail": reply?.picked ?? ""])
        if ok { return }
        setDraft([text, drafts[chat] ?? ""].filter { !$0.isEmpty }.joined(separator: "\n"), for: chat)
        trays[chat] = files + (trays[chat] ?? [])
        if replies[chat] == nil { replies[chat] = reply }
    }

    func attach(_ name: String, _ data: Data, to chat: String) async {
        if (trays[chat]?.count ?? 0) >= 10 { return say("一次最多发 10 个文件") }
        if data.count > 30 << 20 { return say("「\(name)」超过 30 MB") }
        if data.isEmpty { return say("「\(name)」是空的") }
        let t = Tray(name: name, size: data.count)
        trays[chat, default: []].append(t)
        let f: Attachment? = await get("upload", ["name": name, "data": data.base64EncodedString()])
        guard let i = trays[chat]?.firstIndex(where: { $0.id == t.id }) else { return }
        if let f { trays[chat]?[i].file = f } else { trays[chat]?.remove(at: i) }
    }

    func quote(_ m: Message, picked: String = "") {
        let card = [m.card?.title ?? "", m.card?.detail ?? ""].filter { !$0.isEmpty }.joined(separator: "\n")
        let text = [picked, m.text, card, m.files.first?.name ?? ""].first { !$0.isEmpty } ?? ""
        replies[m.chatId] = Reply(id: m.id, who: m.isMine ? "自己" : name(m.sender), text: text, picked: picked)
    }

    /// 发消息时能点名的。
    func mentionable(_ c: Chat) -> [(name: String, id: String, intro: String)] {
        guard c.isGroup else { return [] }
        let list = c.members.compactMap(bot).map { ($0.name, $0.id, $0.intro) }
        return list.count > 1 ? list + [("所有人", "all", "每个成员都回答")] : list
    }

    func names(_ c: Chat) -> [String] { c.members.compactMap { bot($0)?.name } + ["所有人"] }
}
