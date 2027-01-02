import Foundation

// 把一个会话的消息排成一行行：日期、谁说的、分工单、带不带原话。规则和 frontend/js/chat.js 的 Messages 一致。

struct Dispatch: Equatable, Sendable {
    var taskId: String
    var who: String // bot id，找不到就是名字
    var name: String
    var title: String
    var state: JobState?
}

struct Row: Identifiable, Equatable, Sendable {
    enum Kind: Equatable, Sendable {
        case day(String)
        case notice(String)
        case mine(Message)
        case theirs(Message, head: Bool, near: Bool, quote: Message?, last: Bool, job: Job?)
        case sheet(by: String, head: Bool, [Dispatch])
        case busy(bot: String, text: String, asking: Bool)
    }
    var id: String
    var kind: Kind
}

enum Rows {
    private static let line = try! NSRegularExpression(pattern: #"^(.+?) 建了任务 #(\d+)「([\s\S]*)」，交给 (.+)$"#)

    private struct Given { var by: String; var who: String; var title: String; var job: Job?; var root: String; var creator: String }

    private static func given(_ m: Message, _ s: Snapshot) -> Given? {
        guard m.kind == "notice" else { return nil }
        let n = m.text as NSString
        guard let g = line.firstMatch(in: m.text, range: NSRange(location: 0, length: n.length)) else { return nil }
        let num = Int(n.substring(with: g.range(at: 2))) ?? 0
        func hit(_ t: Job) -> Bool { m.taskId.isEmpty ? t.num == num : t.id == m.taskId }
        let job = s.tasks.first { t in t.chatId == m.chatId && (hit(t) || t.merged.contains(where: hit)) }
        return Given(by: n.substring(with: g.range(at: 1)), who: n.substring(with: g.range(at: 4)), title: job?.title ?? n.substring(with: g.range(at: 3)),
                     job: job, root: m.rootId.isEmpty ? job?.rootId ?? "" : m.rootId, creator: job?.creator ?? "")
    }

    static func build(_ list: [Message], chat: Chat, in s: Snapshot, streams: [String: Stream], now: Date = Date(), calendar: Calendar = .current) -> [Row] {
        var rows: [Row] = []
        let runs = s.runs.filter { $0.chatId == chat.id }
        let running = Set(runs.filter { $0.status == "running" }.map(\.id))
        // 每一轮最后一段话在哪；还在忙的先不算。
        var ends: [String: String] = [:]
        for m in list where m.kind == "text" && !m.runId.isEmpty && !running.contains(m.runId) { ends[m.runId] = m.id }
        let byId = Dictionary(list.map { ($0.id, $0) }, uniquingKeysWith: { _, b in b })
        let jobs = Dictionary(s.tasks.map { ($0.id, $0) }, uniquingKeysWith: { _, b in b })

        struct Prev { var sender: String; var created: Date?; var kind = ""; var taskId = ""; var runId = ""; var replyTo = ""; var card = false }
        var prev: Prev?
        var asked: String? // 往上最近的那条用户消息
        var sheet: (at: Int, by: String, root: String)?
        var day: Date?

        for m in list {
            let at = m.created.real ?? now
            if let d = day, !calendar.isDate(d, inSameDayAs: at) {
                rows.append(Row(id: "day" + m.id, kind: .day(Status.day(at, now: now, calendar: calendar))))
                prev = nil
                sheet = nil
            }
            day = at
            // 同一个人在同一轮里连着派的活合成一张分工单。中间隔了别的消息就另起一张。
            if let g = given(m, s) {
                let who = s.bots.first { $0.name == g.who }
                let one = Dispatch(taskId: g.job?.id ?? "", who: who?.id ?? g.who, name: g.who, title: g.title, state: g.job.map { Status.of($0, in: s, streams: streams) })
                if let x = sheet, x.by == g.by, x.root == g.root, case let .sheet(by, head, items) = rows[x.at].kind {
                    rows[x.at].kind = .sheet(by: by, head: head, items + [one])
                    continue
                }
                let by = !g.creator.isEmpty ? g.creator : g.by == s.settings.userName ? "user" : s.bots.first { $0.name == g.by }?.id ?? g.by
                rows.append(Row(id: m.id, kind: .sheet(by: by, head: prev?.sender != by, [one])))
                sheet = (rows.count - 1, g.by, g.root)
                prev = Prev(sender: by, created: m.created)
                continue
            }
            sheet = nil
            if m.kind == "notice" {
                rows.append(Row(id: m.id, kind: .notice(m.text)))
                prev = Prev(sender: m.sender, created: m.created, kind: "notice")
                continue
            }
            if m.isMine {
                asked = m.id
                rows.append(Row(id: m.id, kind: .mine(m)))
                prev = Prev(sender: m.sender, created: m.created, kind: m.kind)
                continue
            }
            // 回的不是眼前这条，就带上原话。同一轮接着说的不重复带。
            var quote: Message?
            if !m.replyTo.isEmpty, let asked, m.replyTo != asked, !(prev?.runId == m.runId && prev?.replyTo == m.replyTo) { quote = byId[m.replyTo] }
            var head = true
            if let p = prev, p.sender == m.sender {
                let same = !p.runId.isEmpty && p.runId == m.runId
                head = !same && (p.kind == "notice" || p.taskId != m.taskId && !p.card || at.timeIntervalSince(p.created.real ?? at) > 300)
            }
            var shown = m
            if m.live, let st = streams[m.runId], st.msgId == m.id { shown.text = st.text }
            let near = m.card != nil && prev?.runId == m.runId && prev?.kind == "text"
            let last = !m.live && (m.runId.isEmpty || ends[m.runId] == m.id)
            rows.append(Row(id: m.id, kind: .theirs(shown, head: head || quote != nil, near: near, quote: quote, last: last, job: m.card == nil ? nil : jobs[m.taskId])))
            prev = Prev(sender: m.sender, created: m.created, kind: m.kind, taskId: m.taskId, runId: m.runId, replyTo: m.replyTo, card: m.card != nil)
        }
        if !chat.isGroup, let b = busy(runs, s, streams) { rows.append(b) }
        return rows
    }

    /// 私聊在最下面说它在忙什么。群聊统一在顶上说。
    private static func busy(_ runs: [Run], _ s: Snapshot, _ streams: [String: Stream]) -> Row? {
        guard let run = runs.first(where: { $0.status == "running" }) ?? runs.first(where: { $0.status == "queued" }) else { return nil }
        let st = streams[run.id]
        if let st, !st.msgId.isEmpty, st.activity.isEmpty { return nil } // 正在聊天里说话，看得见
        let asking = s.cards.contains { $0.runId == run.id && $0.kind == "permission" }
        let text = asking ? "等你点头" : run.status != "running" ? "排队中" : Status.doing(run, streams) ?? "在想"
        return Row(id: "busy" + run.botId, kind: .busy(bot: run.botId, text: text, asking: asking))
    }
}
