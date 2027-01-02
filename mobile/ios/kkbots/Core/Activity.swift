import Foundation

// 群里谁在忙：顶上一行字，点开看每个人。意思和 frontend/js/activity.js 一致。

struct Activity: Equatable, Sendable {
    struct Person: Equatable, Identifiable, Sendable {
        var id: String
        var tone: Tone
        var label: String
        var note: String
        var card: Pending?
        var taskId: String
        var runId: String
        var since: Date?
        var last: Date?
    }
    struct Line: Equatable, Identifiable, Sendable {
        var at: Date
        var text: String
        var id: String { "\(at.timeIntervalSince1970)" + text }
    }
    var people: [Person] = []
    var history: [Line] = []
    var title = ""
    var caption = ""
    var tone = Tone.plain

    private static let asks = ["permission": ("等待授权", "等你确认后再继续"), "limit": ("等待放行", "已到这轮互相点名的上限"), "question": ("等待答复", "还有一个问题需要你回答"),
                               "review": ("等待验收", "成果已提交，等你验收"), "timeout": ("执行中断", "这轮已停止，可以在原消息里看原因")]
    private static let doings = ["回复": "正在回复", "运行命令": "正在执行命令", "修改文件": "正在修改文件", "查看": "正在查看文件", "搜索文件": "正在搜索文件", "搜索网页": "正在搜索网页",
                                 "看网页": "正在查看网页", "使用工具": "正在使用工具", "收到工具结果": "正在处理工具结果", "请求授权": "已请求授权", "已获授权": "已获授权", "操作被拒绝": "上一步未获允许", "更新进度": "已更新任务进度"]

    static func of(_ c: Chat, in s: Snapshot, streams: [String: Stream], messages: [Message], now: Date = Date()) -> Activity {
        var a = Activity()
        let name = Dictionary(s.bots.map { ($0.id, $0.name) }, uniquingKeysWith: { x, _ in x })
        func who(_ id: String) -> String { name[id] ?? "成员" }
        func record(_ d: Date?, _ text: String) { if let d = d.real, !a.history.contains(where: { $0.at == d && $0.text == text }) { a.history.append(Line(at: d, text: text)) } }
        let runs = s.runs.filter { $0.chatId == c.id }, cards = s.cards.filter { $0.chatId == c.id && asks[$0.kind] != nil }
        var used = Set<String>(), watch: [String: [String]] = [:], titles = Set<String>()

        func add(_ r: Run?, _ card: Pending?) {
            let bot = r?.botId ?? card?.botId ?? "", taskId = [r?.taskId ?? "", card?.taskId ?? ""].first { !$0.isEmpty } ?? ""
            let job = s.tasks.first { $0.id == taskId }
            let root = [r?.rootId ?? "", card?.rootId ?? ""].first { !$0.isEmpty } ?? ""
            let steps = r.map { !$0.steps.isEmpty ? $0.steps : streams[$0.id]?.steps ?? [] } ?? []
            var p = Person(id: bot, tone: .run, label: "执行中", note: "", card: card, taskId: taskId, runId: r?.id ?? "", since: r?.started.real ?? r?.created, last: steps.last?.at ?? r?.started.real ?? r?.created)
            if let card, let x = asks[card.kind] {
                p.tone = card.kind == "timeout" ? .bad : .ask
                (p.label, p.note, p.last) = (x.0, x.1, card.at)
                used.insert(card.id)
            } else if let r, let end = r.ended.real {
                p.tone = r.status == "failed" ? .bad : r.status == "stopped" ? .plain : .ok
                p.label = r.status == "failed" ? "执行中断" : r.status == "stopped" ? "已停止" : job?.status == "done" ? "已完成" : "本轮结束"
                p.last = end
            } else if let r, r.status != "running" {
                (p.tone, p.label, p.note) = (.plain, r.status == "held" ? "等待放行" : "等待启动", (r.after.real ?? .distantPast) > now ? "稍后自动重试" : "等待开始执行")
            } else {
                let now2 = steps.last.flatMap { doings[$0.action] }
                if let l = p.last.real, now.timeIntervalSince(l) >= 120 {
                    p.tone = .ask
                    p.label = "\(Int(now.timeIntervalSince(l) / 60)) 分钟无新进展"
                    p.note = now2.map { "上次动态 · " + $0 } ?? "暂未收到新输出"
                } else { p.note = now2 ?? (r?.kind == "report" ? "正在汇总进展" : job?.title ?? "") }
            }
            titles.insert(job?.title ?? messages.first { $0.id == root }?.text.replacingOccurrences(of: #"^(@\S+\s+)+"#, with: "", options: .regularExpression) ?? "")
            record(r?.started, who(bot) + " 开始处理")
            for x in steps where doings[x.action] != nil { record(x.at, who(bot) + " " + (x.action == "查看" ? "查看文件" : x.action)) }
            if card != nil || r?.ended.real != nil { record(p.last, who(bot) + " " + p.label) }
            if let r, r.ended.real == nil {
                for w in [r.watcher, job?.creator ?? ""] where !w.isEmpty && w != bot && c.members.contains(w) {
                    if !(watch[w] ?? []).contains(bot) { watch[w, default: []].append(bot) }
                }
            }
            if let i = a.people.firstIndex(where: { $0.id == bot }) { if rank(p.tone) < rank(a.people[i].tone) { a.people[i] = p } } else { a.people.append(p) }
        }

        for r in runs {
            let card = cards.first { $0.runId == r.id || $0.kind == "limit" && r.status == "held" && $0.rootId == r.rootId }
            if card == nil, r.kind == "aside" && runs.contains(where: { $0.botId == r.botId && $0.kind != "aside" })
                || r.following.contains(where: { id in runs.contains { $0.botId == id && $0.watcher == r.botId } }) { continue }
            add(r, card)
        }
        for k in cards where !used.contains(k.id) { add(nil, k) }
        let active = !a.people.isEmpty
        if !active {
            let recent = s.recent.filter { $0.chatId == c.id && now.timeIntervalSince($0.ended.real ?? .distantPast) < 120 }
            if let last = recent.last { for r in recent where r.id == last.id || !last.rootId.isEmpty && r.rootId == last.rootId { add(r, nil) } }
        }
        a.people.sort { rank($0.tone) < rank($1.tone) }
        for (w, targets) in watch.sorted(by: { $0.key < $1.key }) where !a.people.contains(where: { $0.id == w }) {
            a.people.append(Person(id: w, tone: .plain, label: "跟进中", note: "等 " + targets.map(who).joined(separator: "、") + " 的结果", taskId: "", runId: ""))
        }
        a.history.sort { $0.at > $1.at }
        a.history = Array(a.history.prefix(12))
        titles.remove("")
        a.title = titles.count > 1 ? "\(titles.count) 项工作" : titles.first ?? "群聊请求"
        if let main = a.people.first {
            a.tone = main.tone
            let run = a.people.filter { $0.tone == .run }.count, follow = a.people.filter { $0.label == "跟进中" }.count, wait = a.people.filter { $0.label == "等待启动" }.count
            a.caption = main.tone == .run ? ["\(run) 人执行中", follow > 0 ? "\(follow) 人跟进" : "", wait > 0 ? "\(wait) 人待启动" : ""].filter { !$0.isEmpty }.joined(separator: " · ") : main.label
            // 都做完了，顶上再留几秒就收起来。
            if !active, now.timeIntervalSince(a.people.compactMap { $0.last.real }.max() ?? .distantPast) > 6 { a.caption = "" }
        }
        return a
    }

    private static func rank(_ t: Tone) -> Int { switch t { case .bad: 0; case .ask: 1; case .run: 2; case .plain: 3; case .ok: 4 } }
}
